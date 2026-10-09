package main

import (
	"context"
	"errors"

	conflictv1 "filevault/gen/conflict/v1"
	filev1 "filevault/gen/file/v1"
	"filevault/pkg/actor"
	"filevault/pkg/audit"
	"filevault/pkg/perm"
	"filevault/pkg/storage"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type server struct {
	conflictv1.UnimplementedConflictServiceServer
	pool  *pgxpool.Pool
	store *storage.Store
	audit *audit.Client
	perm  *perm.Checker
	files filev1.FileServiceClient
}

const conflictRow = `SELECT c.id, c.file_id, f.name, c.base_version, c.current_version,
	c.incoming_hash, c.incoming_size, c.status,
	COALESCE(c.detected_by::text, ''), EXTRACT(EPOCH FROM c.detected_at)::bigint,
	COALESCE(c.resolved_by::text, ''),
	COALESCE(EXTRACT(EPOCH FROM c.resolved_at)::bigint, 0),
	COALESCE(c.resolution, '')
	FROM conflicts c JOIN files f ON f.id = c.file_id`

func scanConflict(row interface{ Scan(...any) error }) (*conflictv1.Conflict, error) {
	c := &conflictv1.Conflict{}
	err := row.Scan(&c.Id, &c.FileId, &c.FileName, &c.BaseVersion, &c.CurrentVersion,
		&c.IncomingHash, &c.IncomingSize, &c.Status, &c.DetectedBy, &c.DetectedAtUnix,
		&c.ResolvedBy, &c.ResolvedAtUnix, &c.Resolution)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// Detect is called by FileService after a failed optimistic commit. It is an
// internal operation: only trusted service callers may record conflicts, and
// only they may assert who the detecting user was.
func (s *server) Detect(ctx context.Context, req *conflictv1.DetectRequest) (*conflictv1.DetectResponse, error) {
	a, err := requireActor(ctx)
	if err != nil {
		return nil, err
	}
	if !a.IsService() {
		return nil, status.Error(codes.PermissionDenied, "Detect is an internal service operation")
	}
	if req.FileId == "" {
		return nil, status.Error(codes.InvalidArgument, "file_id is required")
	}
	if req.CurrentVersion <= req.BaseVersion {
		return nil, status.Error(codes.InvalidArgument, "current_version must exceed base_version")
	}

	var detectedBy *string
	if req.DetectedBy != "" {
		detectedBy = &req.DetectedBy
	}
	c := &conflictv1.Conflict{
		FileId:         req.FileId,
		BaseVersion:    req.BaseVersion,
		CurrentVersion: req.CurrentVersion,
		IncomingHash:   req.IncomingHash,
		IncomingSize:   req.IncomingSize,
		Status:         "open",
		DetectedBy:     req.DetectedBy,
	}
	err = s.pool.QueryRow(ctx, `
		INSERT INTO conflicts (file_id, base_version, current_version, incoming_hash, incoming_size, detected_by)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, EXTRACT(EPOCH FROM detected_at)::bigint`,
		req.FileId, req.BaseVersion, req.CurrentVersion, req.IncomingHash, req.IncomingSize, detectedBy,
	).Scan(&c.Id, &c.DetectedAtUnix)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "insert conflict: %v", err)
	}

	actorName := ""
	if detectedBy != nil {
		_ = s.pool.QueryRow(ctx, `SELECT username FROM users WHERE id = $1`, *detectedBy).
			Scan(&actorName)
	}
	if actorName == "" {
		actorName = "file-service"
	}
	s.audit.MustLog(ctx, req.DetectedBy, actorName, "conflict.detected", "file", req.FileId,
		map[string]any{
			"conflict_id":     c.Id,
			"base_version":    req.BaseVersion,
			"current_version": req.CurrentVersion,
		})
	return &conflictv1.DetectResponse{Conflict: c}, nil
}

func (s *server) GetConflict(ctx context.Context, req *conflictv1.GetConflictRequest) (*conflictv1.GetConflictResponse, error) {
	if _, err := requireActor(ctx); err != nil {
		return nil, err
	}
	c, err := s.loadConflict(ctx, req.ConflictId)
	if err != nil {
		return nil, err
	}
	if err := s.perm.Require(ctx, c.FileId, "read"); err != nil {
		return nil, err
	}
	return &conflictv1.GetConflictResponse{Conflict: c}, nil
}

func (s *server) ListConflicts(ctx context.Context, req *conflictv1.ListConflictsRequest) (*conflictv1.ListConflictsResponse, error) {
	if _, err := requireActor(ctx); err != nil {
		return nil, err
	}
	if req.FileId == "" {
		return nil, status.Error(codes.InvalidArgument, "file_id is required")
	}
	if err := s.perm.Require(ctx, req.FileId, "read"); err != nil {
		return nil, err
	}
	query := conflictRow + ` WHERE c.file_id::text = $1`
	args := []any{req.FileId}
	if req.OnlyOpen {
		query += ` AND c.status = 'open'`
	}
	query += ` ORDER BY c.detected_at DESC`

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list conflicts: %v", err)
	}
	defer rows.Close()

	resp := &conflictv1.ListConflictsResponse{}
	for rows.Next() {
		c, err := scanConflict(rows)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "scan conflict: %v", err)
		}
		resp.Conflicts = append(resp.Conflicts, c)
	}
	return resp, rows.Err()
}

// Resolve applies a resolution strategy and commits the result as a new
// version through the File Service.
func (s *server) Resolve(ctx context.Context, req *conflictv1.ResolveRequest) (*conflictv1.ResolveResponse, error) {
	a, err := requireActor(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.loadConflict(ctx, req.ConflictId)
	if err != nil {
		return nil, err
	}
	if c.Status != "open" {
		return nil, status.Error(codes.FailedPrecondition, "conflict already resolved")
	}
	if err := s.perm.Require(ctx, c.FileId, "edit"); err != nil {
		return nil, err
	}

	switch req.Strategy {
	case "", "auto_merge":
		return s.resolveAutoMerge(ctx, a, c, req.DryRun)
	case "manual":
		if len(req.MergedContent) == 0 {
			return nil, status.Error(codes.InvalidArgument, "merged_content is required for manual resolution")
		}
		newVersion, err := s.commit(ctx, c.FileId, req.MergedContent, "manual conflict resolution")
		if err != nil {
			return nil, err
		}
		return s.finish(ctx, a, c, "manual_merge", newVersion, req.MergedContent, true)
	case "overwrite":
		incoming, err := s.store.Open(c.IncomingHash)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "open incoming content: %v", err)
		}
		newVersion, err := s.commit(ctx, c.FileId, incoming, "conflict resolved by overwriting")
		if err != nil {
			return nil, err
		}
		return s.finish(ctx, a, c, "overwrite", newVersion, incoming, false)
	case "keep_current":
		var current int32
		if err := s.pool.QueryRow(ctx,
			`SELECT current_version FROM files WHERE id = $1`, c.FileId).Scan(&current); err != nil {
			return nil, status.Errorf(codes.Internal, "read file: %v", err)
		}
		if _, err := s.markResolved(ctx, c.Id, a.ID, "keep_current"); err != nil {
			return nil, err
		}
		s.auditResolved(ctx, a, c, "keep_current", current)
		refreshed, _ := s.loadConflict(ctx, c.Id)
		return &conflictv1.ResolveResponse{Conflict: refreshed, FileId: c.FileId, NewVersion: current}, nil
	default:
		return nil, status.Error(codes.InvalidArgument,
			"strategy must be auto_merge, manual, overwrite or keep_current")
	}
}

func (s *server) resolveAutoMerge(ctx context.Context, a actor.Actor, c *conflictv1.Conflict, dryRun bool) (*conflictv1.ResolveResponse, error) {
	for attempt := 0; attempt < 3; attempt++ {
		base, current, incoming, _, err := s.loadTriple(ctx, c)
		if err != nil {
			return nil, err
		}
		merged, clean := ThreeWayMerge(base, current, incoming)
		mergedBytes := []byte(merged)

		if !clean {
			return &conflictv1.ResolveResponse{
				Conflict:      c,
				AutoMerged:    false,
				MergedContent: mergedBytes,
				FileId:        c.FileId,
			}, nil
		}
		if dryRun {
			return &conflictv1.ResolveResponse{
				Conflict:      c,
				AutoMerged:    true,
				MergedContent: mergedBytes,
				FileId:        c.FileId,
			}, nil
		}

		newVersion, err := s.commit(ctx, c.FileId, mergedBytes, "auto conflict merge")
		if status.Code(err) == codes.FailedPrecondition {
			continue // file moved on; re-read and merge again
		}
		if err != nil {
			return nil, err
		}
		return s.finish(ctx, a, c, "auto_merged", newVersion, mergedBytes, true)
	}
	return nil, status.Error(codes.FailedPrecondition,
		"file keeps changing concurrently, please retry")
}

// finish marks the conflict resolved and builds the response.
func (s *server) finish(ctx context.Context, a actor.Actor, c *conflictv1.Conflict,
	resolution string, newVersion int32, content []byte, autoMerged bool,
) (*conflictv1.ResolveResponse, error) {
	if _, err := s.markResolved(ctx, c.Id, a.ID, resolution); err != nil {
		return nil, err
	}
	s.auditResolved(ctx, a, c, resolution, newVersion)
	refreshed, err := s.loadConflict(ctx, c.Id)
	if err != nil {
		refreshed = c
	}
	return &conflictv1.ResolveResponse{
		Conflict:      refreshed,
		AutoMerged:    autoMerged,
		MergedContent: content,
		NewVersion:    newVersion,
		FileId:        c.FileId,
	}, nil
}

// commit pushes content through the File Service with a fresh base version,
// retrying the read when another writer wins the race. The caller's JWT is
// propagated by the client interceptor so the version is attributed to them.
func (s *server) commit(ctx context.Context, fileID string, content []byte, comment string) (int32, error) {
	for attempt := 0; attempt < 3; attempt++ {
		var current int32
		if err := s.pool.QueryRow(ctx,
			`SELECT current_version FROM files WHERE id = $1 AND NOT is_deleted`, fileID,
		).Scan(&current); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return 0, status.Error(codes.NotFound, "file not found")
			}
			return 0, status.Errorf(codes.Internal, "read file: %v", err)
		}
		resp, err := s.files.CommitEdit(ctx, &filev1.CommitEditRequest{
			FileId:      fileID,
			Content:     content,
			BaseVersion: current,
			Comment:     comment,
		})
		if err != nil {
			return 0, status.Errorf(codes.Internal, "commit through file service: %v", err)
		}
		if resp.Conflict {
			continue
		}
		return resp.CurrentVersion, nil
	}
	return 0, status.Error(codes.FailedPrecondition, "file changed concurrently, please retry")
}

// loadTriple reads base, current and incoming content for a conflict.
func (s *server) loadTriple(ctx context.Context, c *conflictv1.Conflict) (base, current, incoming string, currentVersion int32, err error) {
	if c.BaseVersion > 0 {
		var hash string
		qErr := s.pool.QueryRow(ctx,
			`SELECT content_hash FROM file_versions WHERE file_id = $1 AND version = $2`,
			c.FileId, c.BaseVersion).Scan(&hash)
		if errors.Is(qErr, pgx.ErrNoRows) {
			return "", "", "", 0, status.Errorf(codes.NotFound, "base version %d not found", c.BaseVersion)
		}
		if qErr != nil {
			return "", "", "", 0, status.Errorf(codes.Internal, "read base version: %v", qErr)
		}
		data, oErr := s.store.Open(hash)
		if oErr != nil {
			return "", "", "", 0, status.Errorf(codes.Internal, "open base content: %v", oErr)
		}
		base = string(data)
	}

	var currentHash string
	if qErr := s.pool.QueryRow(ctx,
		`SELECT current_version, content_hash FROM files WHERE id = $1 AND NOT is_deleted`,
		c.FileId).Scan(&currentVersion, &currentHash); qErr != nil {
		if errors.Is(qErr, pgx.ErrNoRows) {
			return "", "", "", 0, status.Error(codes.NotFound, "file not found")
		}
		return "", "", "", 0, status.Errorf(codes.Internal, "read file: %v", qErr)
	}
	curData, oErr := s.store.Open(currentHash)
	if oErr != nil {
		return "", "", "", 0, status.Errorf(codes.Internal, "open current content: %v", oErr)
	}
	current = string(curData)

	incData, oErr := s.store.Open(c.IncomingHash)
	if oErr != nil {
		return "", "", "", 0, status.Errorf(codes.Internal, "open incoming content: %v", oErr)
	}
	incoming = string(incData)
	return base, current, incoming, currentVersion, nil
}

func (s *server) loadConflict(ctx context.Context, id string) (*conflictv1.Conflict, error) {
	if id == "" {
		return nil, status.Error(codes.InvalidArgument, "conflict_id is required")
	}
	c, err := scanConflict(s.pool.QueryRow(ctx, conflictRow+` WHERE c.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, status.Error(codes.NotFound, "conflict not found")
	}
	if err != nil {
		return nil, status.Errorf(codes.Internal, "read conflict: %v", err)
	}
	return c, nil
}

func (s *server) markResolved(ctx context.Context, conflictID, actorID, resolution string) (bool, error) {
	var by *string
	if actorID != "" {
		by = &actorID
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE conflicts SET status = 'resolved', resolved_by = $2, resolved_at = now(), resolution = $3
		WHERE id = $1 AND status = 'open'`, conflictID, by, resolution)
	if err != nil {
		return false, status.Errorf(codes.Internal, "resolve conflict: %v", err)
	}
	if tag.RowsAffected() == 0 {
		return false, status.Error(codes.FailedPrecondition, "conflict already resolved")
	}
	return true, nil
}

func (s *server) auditResolved(ctx context.Context, a actor.Actor, c *conflictv1.Conflict, resolution string, newVersion int32) {
	name := a.Username
	if a.IsService() {
		name = a.Service
	}
	s.audit.MustLog(ctx, a.ID, name, "conflict.resolved", "file", c.FileId,
		map[string]any{
			"conflict_id": c.Id,
			"resolution":  resolution,
			"new_version": newVersion,
		})
}

func requireActor(ctx context.Context) (actor.Actor, error) {
	a, ok := actor.From(ctx)
	if !ok {
		return actor.Actor{}, status.Error(codes.Unauthenticated, "missing credentials")
	}
	return a, nil
}
