package main

import (
	"context"
	"errors"
	"strings"

	conflictv1 "filevault/gen/conflict/v1"
	filev1 "filevault/gen/file/v1"
	"filevault/pkg/actor"
	"filevault/pkg/audit"
	"filevault/pkg/middleware"
	"filevault/pkg/perm"
	"filevault/pkg/storage"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type server struct {
	filev1.UnimplementedFileServiceServer
	pool     *pgxpool.Pool
	store    *storage.Store
	audit    *audit.Client
	perm     *perm.Checker
	conflict conflictv1.ConflictServiceClient
}

func (s *server) UploadFile(ctx context.Context, req *filev1.UploadFileRequest) (*filev1.UploadFileResponse, error) {
	a, ok := actor.From(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing credentials")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 255 {
		return nil, status.Error(codes.InvalidArgument, "file name must be 1-255 characters")
	}
	if req.TeamId != "" && !a.IsService() {
		if err := s.requireTeamMember(ctx, req.TeamId, a.ID); err != nil {
			return nil, err
		}
	}

	hash, err := s.store.Save(req.Content)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "store content: %v", err)
	}
	mime := req.MimeType
	if mime == "" {
		mime = "application/octet-stream"
	}
	comment := req.Comment
	if comment == "" {
		comment = "initial upload"
	}
	owner := a.ID
	if a.IsService() {
		return nil, status.Error(codes.PermissionDenied, "services cannot own files")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "begin tx: %v", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var m *filev1.FileMetadata
	var teamID *string
	if req.TeamId != "" {
		teamID = &req.TeamId
	}
	row := tx.QueryRow(ctx, `
		INSERT INTO files (name, owner_id, team_id, current_version, content_hash, size_bytes, mime_type)
		VALUES ($1, $2, $3, 1, $4, $5, $6)
		RETURNING id, name, owner_id,
		          (SELECT u.username FROM users u WHERE u.id = files.owner_id),
		          COALESCE(team_id::text, ''), current_version,
		          content_hash, size_bytes, mime_type,
		          EXTRACT(EPOCH FROM created_at)::bigint,
		          EXTRACT(EPOCH FROM updated_at)::bigint`,
		name, owner, teamID, hash, int64(len(req.Content)), mime,
	)
	m, err = scanFile(row)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "insert file: %v", err)
	}
	m.OwnerName = a.Username

	if _, err := tx.Exec(ctx, `
		INSERT INTO file_versions (file_id, version, content_hash, size_bytes, created_by, comment)
		VALUES ($1, 1, $2, $3, $4, $5)`,
		m.Id, hash, int64(len(req.Content)), a.ID, comment,
	); err != nil {
		return nil, status.Errorf(codes.Internal, "insert version: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, status.Errorf(codes.Internal, "commit: %v", err)
	}

	s.audit.MustLog(ctx, a.ID, a.Username, "file.upload", "file", m.Id,
		map[string]any{"name": name, "size": len(req.Content), "hash": hash, "team_id": req.TeamId})
	return &filev1.UploadFileResponse{File: m}, nil
}

func (s *server) CommitEdit(ctx context.Context, req *filev1.CommitEditRequest) (*filev1.CommitEditResponse, error) {
	a, ok := actor.From(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing credentials")
	}
	if req.FileId == "" {
		return nil, status.Error(codes.InvalidArgument, "file_id is required")
	}
	if a.IsService() {
		return nil, status.Error(codes.PermissionDenied, "services cannot commit versions")
	}
	if err := s.perm.Require(ctx, req.FileId, "edit"); err != nil {
		return nil, err
	}

	// Persist the incoming content first: it must survive even if the
	// commit loses the optimistic race (it becomes the merge input).
	hash, err := s.store.Save(req.Content)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "store content: %v", err)
	}
	size := int64(len(req.Content))

	resp, err := s.tryCommit(ctx, a, req.FileId, hash, size, req.BaseVersion, req.Comment)
	if err == nil {
		return resp, nil
	}
	if status.Code(err) != codes.FailedPrecondition {
		return nil, err
	}
	// Optimistic concurrency failed: register the conflict.
	current := int32(0)
	if serr := s.pool.QueryRow(ctx,
		`SELECT current_version FROM files WHERE id = $1 AND NOT is_deleted`, req.FileId,
	).Scan(&current); serr != nil {
		return nil, status.Errorf(codes.Internal, "re-read file: %v", serr)
	}
	detectedBy := a.ID
	dctx := middleware.WithServiceIdentity(ctx, "file-service")
	dresp, derr := s.conflict.Detect(dctx, &conflictv1.DetectRequest{
		FileId:         req.FileId,
		BaseVersion:    req.BaseVersion,
		CurrentVersion: current,
		IncomingHash:   hash,
		IncomingSize:   size,
		DetectedBy:     detectedBy,
	})
	if derr != nil {
		return nil, status.Errorf(codes.Internal, "register conflict: %v", derr)
	}
	return &filev1.CommitEditResponse{
		Conflict:       true,
		ConflictId:     dresp.Conflict.Id,
		CurrentVersion: current,
	}, nil
}

// tryCommit performs the optimistic compare-and-swap. A mismatch between
// base_version and the stored current_version (or a UNIQUE violation on
// file_versions, i.e. a concurrent writer) yields FailedPrecondition.
func (s *server) tryCommit(ctx context.Context, a actor.Actor, fileID, hash string, size int64, baseVersion int32, comment string) (*filev1.CommitEditResponse, error) {
	var current int32
	var currentHash string
	err := s.pool.QueryRow(ctx,
		`SELECT current_version, content_hash FROM files WHERE id = $1 AND NOT is_deleted`, fileID,
	).Scan(&current, &currentHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, status.Error(codes.NotFound, "file not found")
	}
	if err != nil {
		return nil, status.Errorf(codes.Internal, "read file: %v", err)
	}
	if baseVersion != current {
		return nil, status.Error(codes.FailedPrecondition, "stale base version")
	}
	if currentHash == hash {
		// Identical content: no new version is created.
		m, err := s.getFileMeta(ctx, fileID)
		if err != nil {
			return nil, err
		}
		return &filev1.CommitEditResponse{CurrentVersion: current, File: m}, nil
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "begin tx: %v", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	newVersion := current + 1
	if _, err := tx.Exec(ctx, `
		INSERT INTO file_versions (file_id, version, content_hash, size_bytes, created_by, comment)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		fileID, newVersion, hash, size, a.ID, comment,
	); err != nil {
		if isUniqueViolation(err) {
			return nil, status.Error(codes.FailedPrecondition, "concurrent write")
		}
		return nil, status.Errorf(codes.Internal, "insert version: %v", err)
	}
	tag, err := tx.Exec(ctx, `
		UPDATE files SET current_version = $2, content_hash = $3, size_bytes = $4, updated_at = now()
		WHERE id = $1 AND current_version = $5 AND NOT is_deleted`,
		fileID, newVersion, hash, size, current,
	)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "update file: %v", err)
	}
	if tag.RowsAffected() != 1 {
		return nil, status.Error(codes.FailedPrecondition, "stale base version")
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, status.Errorf(codes.Internal, "commit: %v", err)
	}

	s.audit.MustLog(ctx, a.ID, a.Username, "file.commit", "file", fileID,
		map[string]any{"version": newVersion, "size": size, "hash": hash, "comment": comment})
	m, err := s.getFileMeta(ctx, fileID)
	if err != nil {
		return nil, err
	}
	return &filev1.CommitEditResponse{CurrentVersion: newVersion, File: m}, nil
}

func (s *server) GetFile(ctx context.Context, req *filev1.GetFileRequest) (*filev1.GetFileResponse, error) {
	if _, ok := actor.From(ctx); !ok {
		return nil, status.Error(codes.Unauthenticated, "missing credentials")
	}
	if err := s.perm.Require(ctx, req.FileId, "read"); err != nil {
		return nil, err
	}
	m, err := s.getFileMeta(ctx, req.FileId)
	if err != nil {
		return nil, err
	}
	return &filev1.GetFileResponse{File: m}, nil
}

func (s *server) ListFiles(ctx context.Context, req *filev1.ListFilesRequest) (*filev1.ListFilesResponse, error) {
	a, ok := actor.From(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing credentials")
	}
	userID := a.ID
	if a.IsService() && req.UserId != "" {
		userID = req.UserId
	}

	rows, err := s.pool.Query(ctx, fileRow+`
		WHERE NOT f.is_deleted AND (
			f.owner_id = $1
			OR (f.team_id IS NOT NULL AND EXISTS (
				SELECT 1 FROM team_members tm WHERE tm.team_id = f.team_id AND tm.user_id = $1))
			OR EXISTS (
				SELECT 1 FROM permissions p WHERE p.file_id = f.id AND (
					p.user_id = $1
					OR (p.team_id IS NOT NULL AND EXISTS (
						SELECT 1 FROM team_members tm2 WHERE tm2.team_id = p.team_id AND tm2.user_id = $1))))
		)
		ORDER BY f.updated_at DESC`, userID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list files: %v", err)
	}
	defer rows.Close()

	resp := &filev1.ListFilesResponse{}
	for rows.Next() {
		m, err := scanFile(rows)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "scan file: %v", err)
		}
		resp.Files = append(resp.Files, m)
	}
	return resp, rows.Err()
}

func (s *server) DownloadFile(ctx context.Context, req *filev1.DownloadFileRequest) (*filev1.DownloadFileResponse, error) {
	if _, ok := actor.From(ctx); !ok {
		return nil, status.Error(codes.Unauthenticated, "missing credentials")
	}
	if err := s.perm.Require(ctx, req.FileId, "read"); err != nil {
		return nil, err
	}

	var (
		m    *filev1.FileMetadata
		hash string
	)
	if req.Version <= 0 {
		var err error
		m, err = s.getFileMeta(ctx, req.FileId)
		if err != nil {
			return nil, err
		}
		hash = m.ContentHash
	} else {
		err := s.pool.QueryRow(ctx, `
			SELECT content_hash FROM file_versions
			WHERE file_id = $1 AND version = $2`, req.FileId, req.Version,
		).Scan(&hash)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "version not found")
		}
		if err != nil {
			return nil, status.Errorf(codes.Internal, "read version: %v", err)
		}
		meta, merr := s.getFileMeta(ctx, req.FileId)
		if merr != nil {
			return nil, merr
		}
		m = meta
	}

	content, err := s.store.Open(hash)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "open content: %v", err)
	}
	s.audit.MustLog(ctx, actorID(ctx), actorName(ctx), "file.download", "file", req.FileId,
		map[string]any{"version": req.Version})
	return &filev1.DownloadFileResponse{File: m, Content: content}, nil
}

func (s *server) DeleteFile(ctx context.Context, req *filev1.DeleteFileRequest) (*filev1.DeleteFileResponse, error) {
	a, ok := actor.From(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing credentials")
	}
	if err := s.perm.Require(ctx, req.FileId, "admin"); err != nil {
		return nil, err
	}
	tag, err := s.pool.Exec(ctx, `UPDATE files SET is_deleted = TRUE WHERE id = $1 AND NOT is_deleted`, req.FileId)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "delete file: %v", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, status.Error(codes.NotFound, "file not found")
	}
	s.audit.MustLog(ctx, a.ID, a.Username, "file.delete", "file", req.FileId, nil)
	return &filev1.DeleteFileResponse{Deleted: true}, nil
}

func (s *server) getFileMeta(ctx context.Context, fileID string) (*filev1.FileMetadata, error) {
	m, err := scanFile(s.pool.QueryRow(ctx, fileRow+` WHERE f.id = $1`+notDeleted, fileID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, status.Error(codes.NotFound, "file not found")
	}
	if err != nil {
		return nil, status.Errorf(codes.Internal, "read file: %v", err)
	}
	return m, nil
}

func (s *server) requireTeamMember(ctx context.Context, teamID, userID string) error {
	var exists bool
	err := s.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM team_members WHERE team_id = $1 AND user_id = $2)`,
		teamID, userID,
	).Scan(&exists)
	if err != nil || !exists {
		return status.Error(codes.PermissionDenied, "you are not a member of this team")
	}
	return nil
}

func actorID(ctx context.Context) string {
	a, _ := actor.From(ctx)
	return a.ID
}

func actorName(ctx context.Context) string {
	a, _ := actor.From(ctx)
	return a.Username
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
