package main

import (
	"context"
	"errors"
	"strings"

	teamv1 "filevault/gen/team/v1"
	"filevault/pkg/actor"
	"filevault/pkg/audit"
	"filevault/pkg/db"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type server struct {
	teamv1.UnimplementedTeamServiceServer
	pool  *pgxpool.Pool
	audit *audit.Client
}

const teamRow = `SELECT t.id, t.name, t.description, t.created_by, u.username,
	EXTRACT(EPOCH FROM t.created_at)::bigint
	FROM teams t JOIN users u ON u.id = t.created_by`

func requireActor(ctx context.Context) (actor.Actor, error) {
	a, ok := actor.From(ctx)
	if !ok {
		return actor.Actor{}, status.Error(codes.Unauthenticated, "missing credentials")
	}
	return a, nil
}

// --- Teams -----------------------------------------------------------------

func (s *server) CreateTeam(ctx context.Context, req *teamv1.CreateTeamRequest) (*teamv1.CreateTeamResponse, error) {
	a, err := requireActor(ctx)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 64 {
		return nil, status.Error(codes.InvalidArgument, "team name must be 1-64 characters")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "begin tx: %v", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	t := &teamv1.Team{Role: teamRoleOwner, CreatedBy: a.ID, CreatedByName: a.Username}
	if err := tx.QueryRow(ctx, `
		INSERT INTO teams (name, description, created_by) VALUES ($1, $2, $3)
		RETURNING id, EXTRACT(EPOCH FROM created_at)::bigint`,
		name, strings.TrimSpace(req.Description), a.ID,
	).Scan(&t.Id, &t.CreatedAtUnix); err != nil {
		return nil, status.Errorf(codes.Internal, "insert team: %v", err)
	}
	t.Name, t.Description = name, strings.TrimSpace(req.Description)
	if _, err := tx.Exec(ctx,
		`INSERT INTO team_members (team_id, user_id, role) VALUES ($1, $2, $3)`,
		t.Id, a.ID, teamRoleOwner,
	); err != nil {
		return nil, status.Errorf(codes.Internal, "insert member: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, status.Errorf(codes.Internal, "commit: %v", err)
	}

	s.audit.MustLog(ctx, a.ID, a.Username, "team.create", "team", t.Id,
		map[string]any{"name": name})
	return &teamv1.CreateTeamResponse{Team: t}, nil
}

func (s *server) GetTeam(ctx context.Context, req *teamv1.GetTeamRequest) (*teamv1.GetTeamResponse, error) {
	a, err := requireActor(ctx)
	if err != nil {
		return nil, err
	}
	t, err := s.loadTeamForMember(ctx, req.TeamId, a.ID)
	if err != nil {
		return nil, err
	}
	return &teamv1.GetTeamResponse{Team: t}, nil
}

func (s *server) ListTeams(ctx context.Context, _ *teamv1.ListTeamsRequest) (*teamv1.ListTeamsResponse, error) {
	a, err := requireActor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, teamRow+`
		JOIN team_members tm ON tm.team_id = t.id AND tm.user_id = $1
		ORDER BY t.name`, a.ID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list teams: %v", err)
	}
	defer rows.Close()

	resp := &teamv1.ListTeamsResponse{}
	for rows.Next() {
		t := &teamv1.Team{}
		if err := rows.Scan(&t.Id, &t.Name, &t.Description, &t.CreatedBy, &t.CreatedByName, &t.CreatedAtUnix); err != nil {
			return nil, status.Errorf(codes.Internal, "scan team: %v", err)
		}
		resp.Teams = append(resp.Teams, t)
	}
	if err := rows.Err(); err != nil {
		return nil, status.Errorf(codes.Internal, "iterate teams: %v", err)
	}

	roleRows, err := s.pool.Query(ctx,
		`SELECT team_id, role FROM team_members WHERE user_id = $1`, a.ID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list roles: %v", err)
	}
	defer roleRows.Close()
	roles := map[string]string{}
	for roleRows.Next() {
		var id, role string
		if err := roleRows.Scan(&id, &role); err != nil {
			return nil, status.Errorf(codes.Internal, "scan role: %v", err)
		}
		roles[id] = role
	}
	for _, t := range resp.Teams {
		t.Role = roles[t.Id]
	}
	return resp, nil
}

func (s *server) loadTeamForMember(ctx context.Context, teamID, userID string) (*teamv1.Team, error) {
	t := &teamv1.Team{}
	err := s.pool.QueryRow(ctx, `SELECT t.id, t.name, t.description, t.created_by, u.username,
		EXTRACT(EPOCH FROM t.created_at)::bigint, tm.role
		FROM teams t JOIN users u ON u.id = t.created_by
		JOIN team_members tm ON tm.team_id = t.id AND tm.user_id = $2
		WHERE t.id = $1`, teamID, userID,
	).Scan(&t.Id, &t.Name, &t.Description, &t.CreatedBy, &t.CreatedByName, &t.CreatedAtUnix, &t.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, status.Error(codes.NotFound, "team not found")
	}
	if err != nil {
		return nil, status.Errorf(codes.Internal, "read team: %v", err)
	}
	return t, nil
}

// --- Members ---------------------------------------------------------------

func (s *server) AddMember(ctx context.Context, req *teamv1.AddMemberRequest) (*teamv1.AddMemberResponse, error) {
	a, err := requireActor(ctx)
	if err != nil {
		return nil, err
	}
	actorRole, err := s.memberRole(ctx, req.TeamId, a.ID)
	if err != nil {
		return nil, err
	}
	if actorRole != teamRoleOwner && actorRole != teamRoleAdmin {
		return nil, status.Error(codes.PermissionDenied, "only owners and admins can add members")
	}

	role := req.Role
	if role == "" {
		role = teamRoleMember
	}
	if !validTeamRole(role) {
		return nil, status.Error(codes.InvalidArgument, "role must be owner, admin or member")
	}
	if role == teamRoleOwner && actorRole != teamRoleOwner {
		return nil, status.Error(codes.PermissionDenied, "only owners can add owners")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "begin: %v", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var userID string
	err = tx.QueryRow(ctx, `SELECT id FROM users WHERE username = $1`, strings.TrimSpace(req.Username)).
		Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, status.Error(codes.NotFound, "user not found")
	}
	if err != nil {
		return nil, status.Errorf(codes.Internal, "lookup user: %v", err)
	}

	m := &teamv1.TeamMember{UserId: userID, Role: role}
	err = tx.QueryRow(ctx, `
		INSERT INTO team_members (team_id, user_id, role) VALUES ($1, $2, $3)
		RETURNING EXTRACT(EPOCH FROM joined_at)::bigint`,
		req.TeamId, userID, role,
	).Scan(&m.JoinedAtUnix)
	if err != nil {
		if db.IsUniqueViolation(err) {
			return nil, status.Error(codes.AlreadyExists, "user is already a member")
		}
		return nil, status.Errorf(codes.Internal, "insert member: %v", err)
	}
	if err := tx.QueryRow(ctx, `SELECT username FROM users WHERE id = $1`, userID).
		Scan(&m.Username); err != nil {
		return nil, status.Errorf(codes.Internal, "lookup username: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, status.Errorf(codes.Internal, "commit: %v", err)
	}

	s.audit.MustLog(ctx, a.ID, a.Username, "team.member_add", "team", req.TeamId,
		map[string]any{"user_id": userID, "username": m.Username, "role": role})
	return &teamv1.AddMemberResponse{Member: m}, nil
}

func (s *server) RemoveMember(ctx context.Context, req *teamv1.RemoveMemberRequest) (*teamv1.RemoveMemberResponse, error) {
	a, err := requireActor(ctx)
	if err != nil {
		return nil, err
	}
	actorRole, err := s.memberRole(ctx, req.TeamId, a.ID)
	if err != nil {
		return nil, err
	}
	targetRole, err := s.memberRole(ctx, req.TeamId, req.UserId)
	if err != nil {
		return nil, err
	}
	if actorRole != teamRoleOwner && actorRole != teamRoleAdmin {
		return nil, status.Error(codes.PermissionDenied, "only owners and admins can remove members")
	}
	if targetRole == teamRoleOwner && actorRole != teamRoleOwner {
		return nil, status.Error(codes.PermissionDenied, "only owners can remove owners")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "begin: %v", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	if targetRole == teamRoleOwner {
		var owners int
		// Lock the owner rows so two concurrent removals cannot each observe
		// a count of 2 and both succeed, leaving the team ownerless.
		if err := tx.QueryRow(ctx,
			`SELECT COUNT(*) FROM (
				SELECT 1 FROM team_members
				WHERE team_id = $1 AND role = 'owner' FOR UPDATE
			) o`, req.TeamId,
		).Scan(&owners); err != nil {
			return nil, status.Errorf(codes.Internal, "count owners: %v", err)
		}
		if owners <= 1 {
			return nil, status.Error(codes.FailedPrecondition, "cannot remove the last owner")
		}
	}

	tag, err := tx.Exec(ctx,
		`DELETE FROM team_members WHERE team_id = $1 AND user_id = $2`, req.TeamId, req.UserId)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "remove member: %v", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, status.Error(codes.NotFound, "member not found")
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, status.Errorf(codes.Internal, "commit: %v", err)
	}
	s.audit.MustLog(ctx, a.ID, a.Username, "team.member_remove", "team", req.TeamId,
		map[string]any{"user_id": req.UserId})
	return &teamv1.RemoveMemberResponse{Removed: true}, nil
}

func (s *server) UpdateMemberRole(ctx context.Context, req *teamv1.UpdateMemberRoleRequest) (*teamv1.UpdateMemberRoleResponse, error) {
	a, err := requireActor(ctx)
	if err != nil {
		return nil, err
	}
	if !validTeamRole(req.Role) {
		return nil, status.Error(codes.InvalidArgument, "role must be owner, admin or member")
	}
	actorRole, err := s.memberRole(ctx, req.TeamId, a.ID)
	if err != nil {
		return nil, err
	}
	targetRole, err := s.memberRole(ctx, req.TeamId, req.UserId)
	if err != nil {
		return nil, err
	}
	if actorRole != teamRoleOwner && actorRole != teamRoleAdmin {
		return nil, status.Error(codes.PermissionDenied, "only owners and admins can change roles")
	}
	if req.Role == teamRoleOwner && actorRole != teamRoleOwner {
		return nil, status.Error(codes.PermissionDenied, "only owners can grant ownership")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "begin: %v", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	if targetRole == teamRoleOwner && req.Role != teamRoleOwner {
		var owners int
		// Lock the owner rows so concurrent demotions cannot race past the
		// last-owner guard.
		if err := tx.QueryRow(ctx,
			`SELECT COUNT(*) FROM (
				SELECT 1 FROM team_members
				WHERE team_id = $1 AND role = 'owner' FOR UPDATE
			) o`, req.TeamId,
		).Scan(&owners); err != nil {
			return nil, status.Errorf(codes.Internal, "count owners: %v", err)
		}
		if owners <= 1 {
			return nil, status.Error(codes.FailedPrecondition, "cannot demote the last owner")
		}
	}

	if _, err := tx.Exec(ctx,
		`UPDATE team_members SET role = $3 WHERE team_id = $1 AND user_id = $2`,
		req.TeamId, req.UserId, req.Role,
	); err != nil {
		return nil, status.Errorf(codes.Internal, "update role: %v", err)
	}

	m := &teamv1.TeamMember{UserId: req.UserId, Role: req.Role}
	if err := tx.QueryRow(ctx,
		`SELECT u.username, EXTRACT(EPOCH FROM tm.joined_at)::bigint
		 FROM team_members tm JOIN users u ON u.id = tm.user_id
		 WHERE tm.team_id = $1 AND tm.user_id = $2`, req.TeamId, req.UserId,
	).Scan(&m.Username, &m.JoinedAtUnix); err != nil {
		return nil, status.Errorf(codes.Internal, "read member: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, status.Errorf(codes.Internal, "commit: %v", err)
	}

	s.audit.MustLog(ctx, a.ID, a.Username, "team.member_role_change", "team", req.TeamId,
		map[string]any{"user_id": req.UserId, "from": targetRole, "to": req.Role})
	return &teamv1.UpdateMemberRoleResponse{Member: m}, nil
}

func (s *server) ListMembers(ctx context.Context, req *teamv1.ListMembersRequest) (*teamv1.ListMembersResponse, error) {
	a, err := requireActor(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := s.memberRole(ctx, req.TeamId, a.ID); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT tm.user_id, u.username, tm.role, EXTRACT(EPOCH FROM tm.joined_at)::bigint
		FROM team_members tm JOIN users u ON u.id = tm.user_id
		WHERE tm.team_id = $1
		ORDER BY tm.joined_at`, req.TeamId)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list members: %v", err)
	}
	defer rows.Close()

	resp := &teamv1.ListMembersResponse{}
	for rows.Next() {
		m := &teamv1.TeamMember{}
		if err := rows.Scan(&m.UserId, &m.Username, &m.Role, &m.JoinedAtUnix); err != nil {
			return nil, status.Errorf(codes.Internal, "scan member: %v", err)
		}
		resp.Members = append(resp.Members, m)
	}
	return resp, rows.Err()
}

func (s *server) memberRole(ctx context.Context, teamID, userID string) (string, error) {
	var role string
	err := s.pool.QueryRow(ctx,
		`SELECT role FROM team_members WHERE team_id = $1 AND user_id = $2`, teamID, userID,
	).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", status.Error(codes.NotFound, "team not found")
	}
	if err != nil {
		return "", status.Errorf(codes.Internal, "read membership: %v", err)
	}
	return role, nil
}
