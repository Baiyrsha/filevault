package main

import (
	"context"
	"errors"
	"os"
	"regexp"
	"strings"
	"time"

	authv1 "filevault/gen/auth/v1"
	"filevault/pkg/actor"
	"filevault/pkg/audit"
	"filevault/pkg/auth"
	"filevault/pkg/db"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var (
	usernameRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,32}$`)
	emailRe    = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
)

type server struct {
	authv1.UnimplementedAuthServiceServer
	pool     *pgxpool.Pool
	audit    *audit.Client
	tokenTTL time.Duration
}

func newServer(pool *pgxpool.Pool, auditClient *audit.Client, ttl string) *server {
	d, err := time.ParseDuration(ttl)
	if err != nil || d <= 0 {
		d = 24 * time.Hour
	}
	return &server{pool: pool, audit: auditClient, tokenTTL: d}
}

func (s *server) Register(ctx context.Context, req *authv1.RegisterRequest) (*authv1.RegisterResponse, error) {
	username := strings.TrimSpace(req.Username)
	email := strings.TrimSpace(strings.ToLower(req.Email))
	switch {
	case !usernameRe.MatchString(username):
		return nil, status.Error(codes.InvalidArgument, "username must be 3-32 chars of letters, digits, '_', '.', '-'")
	case !emailRe.MatchString(email):
		return nil, status.Error(codes.InvalidArgument, "invalid email address")
	case len(req.Password) < 8:
		return nil, status.Error(codes.InvalidArgument, "password must be at least 8 characters")
	case len(req.Password) > 72:
		// bcrypt only considers the first 72 bytes; reject longer inputs
		// rather than silently truncating them.
		return nil, status.Error(codes.InvalidArgument, "password must be at most 72 bytes")
	}

	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "hash password: %v", err)
	}

	var u authv1.User
	err = s.pool.QueryRow(ctx, `
		INSERT INTO users (username, email, password_hash)
		VALUES ($1, $2, $3)
		RETURNING id, username, email, EXTRACT(EPOCH FROM created_at)::bigint`,
		username, email, hash,
	).Scan(&u.Id, &u.Username, &u.Email, &u.CreatedAtUnix)
	if err != nil {
		if db.IsUniqueViolation(err) {
			return nil, status.Error(codes.AlreadyExists, "username or email already taken")
		}
		return nil, status.Errorf(codes.Internal, "insert user: %v", err)
	}

	s.audit.MustLog(ctx, u.Id, u.Username, "auth.register", "user", u.Id,
		map[string]any{"email": email})
	return &authv1.RegisterResponse{User: &u}, nil
}

func (s *server) Login(ctx context.Context, req *authv1.LoginRequest) (*authv1.LoginResponse, error) {
	var (
		id, username, hash string
	)
	err := s.pool.QueryRow(ctx,
		`SELECT id, username, password_hash FROM users WHERE username = $1`,
		strings.TrimSpace(req.Username),
	).Scan(&id, &username, &hash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.Unauthenticated, "invalid credentials")
		}
		return nil, status.Errorf(codes.Internal, "lookup user: %v", err)
	}
	if !auth.CheckPassword(hash, req.Password) {
		return nil, status.Error(codes.Unauthenticated, "invalid credentials")
	}

	secret := os.Getenv("JWT_SECRET")
	token, err := auth.IssueToken(secret, id, username, s.tokenTTL)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "issue token: %v", err)
	}

	var u authv1.User
	u.Id, u.Username = id, username
	_ = s.pool.QueryRow(ctx, `SELECT email, EXTRACT(EPOCH FROM created_at)::bigint FROM users WHERE id = $1`, id).
		Scan(&u.Email, &u.CreatedAtUnix)

	s.audit.MustLog(ctx, id, username, "auth.login", "user", id, nil)
	return &authv1.LoginResponse{Token: token, User: &u}, nil
}

func (s *server) ValidateToken(ctx context.Context, req *authv1.ValidateTokenRequest) (*authv1.ValidateTokenResponse, error) {
	id, username, err := auth.ParseToken(os.Getenv("JWT_SECRET"), req.Token)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "invalid token")
	}
	return &authv1.ValidateTokenResponse{UserId: id, Username: username}, nil
}

func (s *server) GetUser(ctx context.Context, req *authv1.GetUserRequest) (*authv1.GetUserResponse, error) {
	a, ok := actor.From(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing credentials")
	}
	u, err := s.getUserByID(ctx, req.UserId)
	if err != nil {
		return nil, err
	}
	// Email is private: only the account owner or an internal service may see it.
	if !a.IsService() && a.ID != u.Id {
		u.Email = ""
	}
	return &authv1.GetUserResponse{User: u}, nil
}

func (s *server) GetUserByUsername(ctx context.Context, req *authv1.GetUserByUsernameRequest) (*authv1.GetUserByUsernameResponse, error) {
	a, ok := actor.From(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing credentials")
	}
	var u authv1.User
	err := s.pool.QueryRow(ctx,
		`SELECT id, username, email, EXTRACT(EPOCH FROM created_at)::bigint FROM users WHERE username = $1`,
		strings.TrimSpace(req.Username),
	).Scan(&u.Id, &u.Username, &u.Email, &u.CreatedAtUnix)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "user not found")
		}
		return nil, status.Errorf(codes.Internal, "lookup user: %v", err)
	}
	// Email is private: only an internal service may see it here.
	if !a.IsService() {
		u.Email = ""
	}
	return &authv1.GetUserByUsernameResponse{User: &u}, nil
}

func (s *server) getUserByID(ctx context.Context, id string) (*authv1.User, error) {
	var u authv1.User
	err := s.pool.QueryRow(ctx,
		`SELECT id, username, email, EXTRACT(EPOCH FROM created_at)::bigint FROM users WHERE id = $1`, id,
	).Scan(&u.Id, &u.Username, &u.Email, &u.CreatedAtUnix)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "user not found")
		}
		return nil, status.Errorf(codes.Internal, "lookup user: %v", err)
	}
	return &u, nil
}
