// Version Control Service: history, comparison and non-destructive revert.
package main

import (
	"context"
	"errors"
	"strconv"
	"unicode/utf8"

	filev1 "filevault/gen/file/v1"
	versionv1 "filevault/gen/version/v1"
	"filevault/pkg/actor"
	"filevault/pkg/audit"
	"filevault/pkg/diff"
	"filevault/pkg/perm"
	"filevault/pkg/storage"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type server struct {
	versionv1.UnimplementedVersionServiceServer
	pool  *pgxpool.Pool
	store *storage.Store
	audit *audit.Client
	perm  *perm.Checker
	files filev1.FileServiceClient
}

const versionRow = `SELECT v.version, v.content_hash, v.size_bytes, v.created_by, u.username,
	v.comment, EXTRACT(EPOCH FROM v.created_at)::bigint
	FROM file_versions v JOIN users u ON u.id = v.created_by`

func (s *server) GetHistory(ctx context.Context, req *versionv1.GetHistoryRequest) (*versionv1.GetHistoryResponse, error) {
	if _, ok := actor.From(ctx); !ok {
		return nil, status.Error(codes.Unauthenticated, "missing credentials")
	}
	if err := s.perm.Require(ctx, req.FileId, "read"); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, versionRow+`
		WHERE v.file_id = $1 ORDER BY v.version DESC`, req.FileId)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "history: %v", err)
	}
	defer rows.Close()

	resp := &versionv1.GetHistoryResponse{}
	for rows.Next() {
		v := &versionv1.FileVersion{}
		if err := rows.Scan(&v.Number, &v.ContentHash, &v.SizeBytes, &v.CreatedBy,
			&v.CreatedByName, &v.Comment, &v.CreatedAtUnix); err != nil {
			return nil, status.Errorf(codes.Internal, "scan version: %v", err)
		}
		resp.Versions = append(resp.Versions, v)
	}
	return resp, rows.Err()
}

func (s *server) GetVersion(ctx context.Context, req *versionv1.GetVersionRequest) (*versionv1.GetVersionResponse, error) {
	if _, ok := actor.From(ctx); !ok {
		return nil, status.Error(codes.Unauthenticated, "missing credentials")
	}
	if err := s.perm.Require(ctx, req.FileId, "read"); err != nil {
		return nil, err
	}
	v, hash, err := s.loadVersion(ctx, req.FileId, req.Number)
	if err != nil {
		return nil, err
	}
	content, err := s.store.Open(hash)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "open content: %v", err)
	}
	return &versionv1.GetVersionResponse{Version: v, Content: content}, nil
}

func (s *server) CompareVersions(ctx context.Context, req *versionv1.CompareVersionsRequest) (*versionv1.CompareVersionsResponse, error) {
	if _, ok := actor.From(ctx); !ok {
		return nil, status.Error(codes.Unauthenticated, "missing credentials")
	}
	if err := s.perm.Require(ctx, req.FileId, "read"); err != nil {
		return nil, err
	}
	if req.From == req.To {
		return &versionv1.CompareVersionsResponse{}, nil
	}

	_, fromHash, err := s.loadVersion(ctx, req.FileId, req.From)
	if err != nil {
		return nil, err
	}
	_, toHash, err := s.loadVersion(ctx, req.FileId, req.To)
	if err != nil {
		return nil, err
	}
	old, err := s.store.Open(fromHash)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "open v%d: %v", req.From, err)
	}
	cur, err := s.store.Open(toHash)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "open v%d: %v", req.To, err)
	}
	if !utf8.Valid(old) || !utf8.Valid(cur) {
		return nil, status.Error(codes.InvalidArgument, "cannot diff binary files")
	}
	return buildDiff(old, cur)
}

// buildDiff computes a line diff between two text revisions, rejecting
// non-UTF-8 (binary) content.
func buildDiff(old, cur []byte) (*versionv1.CompareVersionsResponse, error) {
	if !utf8.Valid(old) || !utf8.Valid(cur) {
		return nil, status.Error(codes.InvalidArgument, "cannot diff binary files")
	}
	ops, adds, dels := diff.Lines(string(old), string(cur))
	resp := &versionv1.CompareVersionsResponse{Additions: int32(adds), Deletions: int32(dels)}
	for _, op := range ops {
		resp.Lines = append(resp.Lines, &versionv1.DiffLine{
			Op:       op.Op,
			FromLine: int32(op.From),
			ToLine:   int32(op.To),
			Text:     op.Text,
		})
	}
	return resp, nil
}

// RevertToVersion is non-destructive: it commits the old content as a new
// version through the File Service, preserving optimistic concurrency.
func (s *server) RevertToVersion(ctx context.Context, req *versionv1.RevertToVersionRequest) (*versionv1.RevertToVersionResponse, error) {
	a, ok := actor.From(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing credentials")
	}
	if err := s.perm.Require(ctx, req.FileId, "edit"); err != nil {
		return nil, err
	}

	_, targetHash, err := s.loadVersion(ctx, req.FileId, req.Version)
	if err != nil {
		return nil, err
	}
	content, err := s.store.Open(targetHash)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "open v%d: %v", req.Version, err)
	}
	comment := req.Comment
	if comment == "" {
		comment = "reverted to version " + strconv.Itoa(int(req.Version))
	}

	// The caller's JWT is propagated by the client interceptor, so the new
	// version is attributed to the requesting user.
	var committed int32
	for attempt := 0; attempt < 3; attempt++ {
		var current int32
		if err := s.pool.QueryRow(ctx,
			`SELECT current_version FROM files WHERE id = $1 AND NOT is_deleted`, req.FileId,
		).Scan(&current); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, status.Error(codes.NotFound, "file not found")
			}
			return nil, status.Errorf(codes.Internal, "read file: %v", err)
		}

		resp, err := s.files.CommitEdit(ctx, &filev1.CommitEditRequest{
			FileId:      req.FileId,
			Content:     content,
			BaseVersion: current,
			Comment:     comment,
		})
		if err != nil {
			return nil, err
		}
		if !resp.Conflict {
			committed = resp.CurrentVersion
			break
		}
		if attempt == 2 {
			return nil, status.Error(codes.FailedPrecondition,
				"file changed concurrently during revert, please retry")
		}
	}
	if committed == 0 {
		return nil, status.Error(codes.Internal, "revert produced no version")
	}

	s.audit.MustLog(ctx, a.ID, a.Username, "version.revert", "file", req.FileId,
		map[string]any{"target_version": req.Version, "new_version": committed, "comment": comment})

	v, _, err := s.loadVersion(ctx, req.FileId, committed)
	if err != nil {
		return nil, err
	}
	return &versionv1.RevertToVersionResponse{Version: v}, nil
}

func (s *server) loadVersion(ctx context.Context, fileID string, number int32) (*versionv1.FileVersion, string, error) {
	v := &versionv1.FileVersion{}
	var hash string
	err := s.pool.QueryRow(ctx, versionRow+` WHERE v.file_id = $1 AND v.version = $2`,
		fileID, number,
	).Scan(&v.Number, &hash, &v.SizeBytes, &v.CreatedBy, &v.CreatedByName, &v.Comment, &v.CreatedAtUnix)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", status.Errorf(codes.NotFound, "version %d not found", number)
	}
	if err != nil {
		return nil, "", status.Errorf(codes.Internal, "read version: %v", err)
	}
	v.ContentHash = hash
	return v, hash, nil
}
