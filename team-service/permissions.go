package main

import (
	"context"
	"errors"
	"strings"

	teamv1 "filevault/gen/team/v1"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const permissionRow = `SELECT p.id, p.file_id, f.name, COALESCE(p.user_id::text, ''), COALESCE(u.username, ''),
	COALESCE(p.team_id::text, ''), COALESCE(t.name, ''), p.role, COALESCE(p.granted_by::text, ''),
	EXTRACT(EPOCH FROM p.created_at)::bigint
	FROM permissions p
	JOIN files f ON f.id = p.file_id
	LEFT JOIN users u ON u.id = p.user_id
	LEFT JOIN teams t ON t.id = p.team_id`

func (s *server) GrantPermission(ctx context.Context, req *teamv1.GrantPermissionRequest) (*teamv1.GrantPermissionResponse, error) {
	a, err := requireActor(ctx)
	if err != nil {
		return nil, err
	}
	if (req.UserId == "") == (req.TeamId == "") {
		return nil, status.Error(codes.InvalidArgument, "exactly one of user_id or team_id is required")
	}
	if !validFileRole(req.Role) {
		return nil, status.Error(codes.InvalidArgument, "role must be read, edit or admin")
	}
	_, role, err := s.checkAccess(ctx, a.ID, req.FileId, roleAdmin)
	if err != nil {
		return nil, err
	}
	if !grants(role, roleAdmin) {
		return nil, status.Error(codes.PermissionDenied, "admin access on the file is required to share it")
	}

	if req.UserId != "" {
		var exists bool
		if err := s.pool.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)`, req.UserId).Scan(&exists); err != nil {
			return nil, status.Errorf(codes.Internal, "lookup user: %v", err)
		}
		if !exists {
			return nil, status.Error(codes.NotFound, "user not found")
		}
		_, err = s.pool.Exec(ctx, `
			INSERT INTO permissions (file_id, user_id, role, granted_by)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (file_id, user_id)
			DO UPDATE SET role = EXCLUDED.role, granted_by = EXCLUDED.granted_by`,
			req.FileId, req.UserId, req.Role, a.ID)
	} else {
		var exists bool
		if err := s.pool.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM teams WHERE id = $1)`, req.TeamId).Scan(&exists); err != nil {
			return nil, status.Errorf(codes.Internal, "lookup team: %v", err)
		}
		if !exists {
			return nil, status.Error(codes.NotFound, "team not found")
		}
		_, err = s.pool.Exec(ctx, `
			INSERT INTO permissions (file_id, team_id, role, granted_by)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (file_id, team_id)
			DO UPDATE SET role = EXCLUDED.role, granted_by = EXCLUDED.granted_by`,
			req.FileId, req.TeamId, req.Role, a.ID)
	}
	if err != nil {
		return nil, status.Errorf(codes.Internal, "grant permission: %v", err)
	}

	p, err := s.loadPermission(ctx, req.FileId, req.UserId, req.TeamId)
	if err != nil {
		return nil, err
	}
	s.audit.MustLog(ctx, a.ID, a.Username, "permission.grant", "file", req.FileId,
		map[string]any{"role": req.Role, "user_id": req.UserId, "team_id": req.TeamId})
	return &teamv1.GrantPermissionResponse{Permission: p}, nil
}

func (s *server) RevokePermission(ctx context.Context, req *teamv1.RevokePermissionRequest) (*teamv1.RevokePermissionResponse, error) {
	a, err := requireActor(ctx)
	if err != nil {
		return nil, err
	}
	var fileID string
	if err := s.pool.QueryRow(ctx,
		`SELECT file_id FROM permissions WHERE id = $1`, req.PermissionId).Scan(&fileID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "permission not found")
		}
		return nil, status.Errorf(codes.Internal, "read permission: %v", err)
	}
	_, role, err := s.checkAccess(ctx, a.ID, fileID, roleAdmin)
	if err != nil {
		return nil, err
	}
	if !grants(role, roleAdmin) {
		return nil, status.Error(codes.PermissionDenied, "admin access on the file is required")
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM permissions WHERE id = $1`, req.PermissionId)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "revoke permission: %v", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, status.Error(codes.NotFound, "permission not found")
	}
	s.audit.MustLog(ctx, a.ID, a.Username, "permission.revoke", "file", fileID,
		map[string]any{"permission_id": req.PermissionId})
	return &teamv1.RevokePermissionResponse{Revoked: true}, nil
}

func (s *server) ListPermissions(ctx context.Context, req *teamv1.ListPermissionsRequest) (*teamv1.ListPermissionsResponse, error) {
	a, err := requireActor(ctx)
	if err != nil {
		return nil, err
	}
	if _, _, err := s.checkAccess(ctx, a.ID, req.FileId, roleRead); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, permissionRow+` WHERE p.file_id = $1 ORDER BY p.created_at`, req.FileId)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list permissions: %v", err)
	}
	defer rows.Close()

	resp := &teamv1.ListPermissionsResponse{}
	for rows.Next() {
		p := &teamv1.Permission{}
		if err := rows.Scan(&p.Id, &p.FileId, &p.FileName, &p.UserId, &p.Username,
			&p.TeamId, &p.TeamName, &p.Role, &p.GrantedBy, &p.CreatedAtUnix); err != nil {
			return nil, status.Errorf(codes.Internal, "scan permission: %v", err)
		}
		resp.Permissions = append(resp.Permissions, p)
	}
	return resp, rows.Err()
}

// CheckAccess is the authoritative authorisation RPC used by other services.
func (s *server) CheckAccess(ctx context.Context, req *teamv1.CheckAccessRequest) (*teamv1.CheckAccessResponse, error) {
	a, err := requireActor(ctx)
	if err != nil {
		return nil, err
	}
	if !validFileRole(req.Action) {
		return nil, status.Error(codes.InvalidArgument, "action must be read, edit or admin")
	}
	// End users may only check their own access; internal services may check
	// on behalf of any user.
	userID := req.UserId
	if !a.IsService() {
		userID = a.ID
	}
	fileID, role, err := s.lookupFile(ctx, req.FileId)
	if errors.Is(err, errFileNotFound) {
		return &teamv1.CheckAccessResponse{Allowed: false, Reason: "file not found"}, nil
	}
	if err != nil {
		return nil, err
	}
	role = s.effectiveRole(ctx, fileID, userID, role)
	reason := ""
	if !grants(role, req.Action) {
		reason = "missing " + req.Action + " permission on this file"
	}
	return &teamv1.CheckAccessResponse{
		Allowed: grants(role, req.Action),
		Role:    role,
		Reason:  reason,
	}, nil
}

// ListAccessibleFileIDs returns every file the user can read: owned files,
// files of their teams, and files explicitly shared with them or their teams.
func (s *server) ListAccessibleFileIDs(ctx context.Context, req *teamv1.ListAccessibleFileIDsRequest) (*teamv1.ListAccessibleFileIDsResponse, error) {
	a, err := requireActor(ctx)
	if err != nil {
		return nil, err
	}
	// End users may only enumerate their own accessible files; internal
	// services may query on behalf of any user.
	userID := req.UserId
	if !a.IsService() {
		userID = a.ID
	}
	rows, err := s.pool.Query(ctx, `
		SELECT f.id FROM files f WHERE NOT f.is_deleted AND (
			f.owner_id = $1
			OR (f.team_id IS NOT NULL AND EXISTS (
				SELECT 1 FROM team_members tm WHERE tm.team_id = f.team_id AND tm.user_id = $1))
			OR EXISTS (
				SELECT 1 FROM permissions p WHERE p.file_id = f.id AND (
					p.user_id = $1
					OR (p.team_id IS NOT NULL AND EXISTS (
						SELECT 1 FROM team_members tm2 WHERE tm2.team_id = p.team_id AND tm2.user_id = $1))))
		)`, userID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list file ids: %v", err)
	}
	defer rows.Close()

	resp := &teamv1.ListAccessibleFileIDsResponse{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, status.Errorf(codes.Internal, "scan file id: %v", err)
		}
		resp.FileIds = append(resp.FileIds, id)
	}
	return resp, rows.Err()
}

var errFileNotFound = errors.New("file not found")

func (s *server) loadPermission(ctx context.Context, fileID, userID, teamID string) (*teamv1.Permission, error) {
	p := &teamv1.Permission{}
	var err error
	if userID != "" {
		err = s.pool.QueryRow(ctx, permissionRow+` WHERE p.file_id = $1 AND p.user_id = $2`,
			fileID, userID).Scan(&p.Id, &p.FileId, &p.FileName, &p.UserId, &p.Username,
			&p.TeamId, &p.TeamName, &p.Role, &p.GrantedBy, &p.CreatedAtUnix)
	} else {
		err = s.pool.QueryRow(ctx, permissionRow+` WHERE p.file_id = $1 AND p.team_id = $2`,
			fileID, teamID).Scan(&p.Id, &p.FileId, &p.FileName, &p.UserId, &p.Username,
			&p.TeamId, &p.TeamName, &p.Role, &p.GrantedBy, &p.CreatedAtUnix)
	}
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "permission not found")
		}
		return nil, status.Errorf(codes.Internal, "read permission: %v", err)
	}
	return p, nil
}

// lookupFile returns the file id and its owner's implicit admin role marker.
func (s *server) lookupFile(ctx context.Context, fileID string) (string, string, error) {
	var ownerID string
	err := s.pool.QueryRow(ctx,
		`SELECT owner_id FROM files WHERE id = $1 AND NOT is_deleted`, fileID).Scan(&ownerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", errFileNotFound
	}
	if err != nil {
		return "", "", status.Errorf(codes.Internal, "read file: %v", err)
	}
	return fileID, ownerID, nil
}

// effectiveRole computes the caller's role on a file:
// owner > explicit per-file grant > team membership > team grant.
func (s *server) effectiveRole(ctx context.Context, fileID, userID, ownerID string) string {
	if userID == "" {
		return ""
	}
	if userID == ownerID {
		return roleAdmin
	}
	var role string
	err := s.pool.QueryRow(ctx,
		`SELECT role FROM permissions WHERE file_id = $1 AND user_id = $2`, fileID, userID).Scan(&role)
	if err == nil {
		return role
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return ""
	}

	var teamID string
	err = s.pool.QueryRow(ctx,
		`SELECT COALESCE(team_id::text, '') FROM files WHERE id = $1`, fileID).Scan(&teamID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return ""
	}
	if teamID != "" {
		err = s.pool.QueryRow(ctx,
			`SELECT role FROM team_members WHERE team_id = $1 AND user_id = $2`,
			teamID, userID).Scan(&role)
		if err == nil {
			return teamRoleToFileRole(role)
		}
	}

	// A file shared with a team the user belongs to grants a role. Pick the
	// strongest grant deterministically rather than an arbitrary LIMIT 1 row.
	err = s.pool.QueryRow(ctx, `
		SELECT p.role FROM permissions p
		JOIN team_members tm ON tm.team_id = p.team_id
		WHERE p.file_id = $1 AND tm.user_id = $2
		ORDER BY CASE p.role WHEN 'admin' THEN 3 WHEN 'edit' THEN 2 WHEN 'read' THEN 1 ELSE 0 END DESC
		LIMIT 1`, fileID, userID).Scan(&role)
	if err == nil {
		return role
	}
	return ""
}

// checkAccess returns the effective role and errors when the file is gone.
func (s *server) checkAccess(ctx context.Context, userID, fileID, action string) (string, string, error) {
	ownerFileID, ownerID, err := s.lookupFile(ctx, fileID)
	if errors.Is(err, errFileNotFound) {
		return "", "", status.Error(codes.NotFound, "file not found")
	}
	if err != nil {
		return "", "", err
	}
	role := s.effectiveRole(ctx, ownerFileID, userID, ownerID)
	reason := ""
	if !grants(role, action) {
		reason = "missing " + strings.TrimSpace(action) + " permission on this file"
	}
	return ownerFileID, role, statusIfDenied(role, action, reason)
}

func statusIfDenied(role, action, reason string) error {
	if grants(role, action) {
		return nil
	}
	return status.Error(codes.PermissionDenied, reason)
}
