package main

import (
	"context"
	"testing"
	"time"

	authv1 "filevault/gen/auth/v1"
	"filevault/pkg/auth"
	"filevault/pkg/db"

	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestRegisterValidation(t *testing.T) {
	s := &server{}
	cases := []struct {
		name string
		req  *authv1.RegisterRequest
	}{
		{"short username", &authv1.RegisterRequest{Username: "ab", Email: "a@b.co", Password: "password1"}},
		{"bad username chars", &authv1.RegisterRequest{Username: "bad name!", Email: "a@b.co", Password: "password1"}},
		{"bad email", &authv1.RegisterRequest{Username: "alice", Email: "not-an-email", Password: "password1"}},
		{"short password", &authv1.RegisterRequest{Username: "alice", Email: "a@b.co", Password: "short"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.Register(context.Background(), tc.req)
			if status.Code(err) != codes.InvalidArgument {
				t.Fatalf("code = %v, want InvalidArgument (err=%v)", status.Code(err), err)
			}
		})
	}
}

func TestValidateToken(t *testing.T) {
	t.Setenv("JWT_SECRET", "unit-secret")
	s := newServer(nil, nil, "1h")

	tok, err := auth.IssueToken("unit-secret", "u-1", "alice", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := s.ValidateToken(context.Background(), &authv1.ValidateTokenRequest{Token: tok})
	if err != nil {
		t.Fatalf("ValidateToken: %v", err)
	}
	if resp.UserId != "u-1" || resp.Username != "alice" {
		t.Fatalf("got %+v", resp)
	}

	if _, err := s.ValidateToken(context.Background(), &authv1.ValidateTokenRequest{Token: "junk"}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("code = %v, want Unauthenticated", status.Code(err))
	}
}

func TestNewServerTokenTTLDefault(t *testing.T) {
	s := newServer(nil, nil, "not-a-duration")
	if s.tokenTTL != 24*time.Hour {
		t.Fatalf("tokenTTL = %v, want 24h", s.tokenTTL)
	}
}

func TestIsUniqueViolation(t *testing.T) {
	if !db.IsUniqueViolation(&pgconn.PgError{Code: "23505"}) {
		t.Fatal("23505 should be a unique violation")
	}
	if db.IsUniqueViolation(&pgconn.PgError{Code: "23503"}) {
		t.Fatal("23503 is a foreign key violation, not unique")
	}
}
