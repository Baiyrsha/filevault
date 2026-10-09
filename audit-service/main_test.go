package main

import (
	"context"
	"testing"

	auditv1 "filevault/gen/audit/v1"
	"filevault/pkg/actor"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestAuditLogRequiresAuthentication(t *testing.T) {
	s := &server{}
	_, err := s.Log(context.Background(), &auditv1.LogRequest{Action: "file.upload"})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("code = %v, want Unauthenticated", status.Code(err))
	}
}

func TestAuditLogRejectsUserActor(t *testing.T) {
	s := &server{}
	ctx := actor.With(context.Background(), actor.Actor{ID: "u1", Username: "alice"})
	_, err := s.Log(ctx, &auditv1.LogRequest{Action: "file.upload"})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("code = %v, want PermissionDenied", status.Code(err))
	}
}

func TestAuditLogRequiresAction(t *testing.T) {
	s := &server{}
	ctx := actor.With(context.Background(), actor.Actor{Service: "file-service"})
	_, err := s.Log(ctx, &auditv1.LogRequest{})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("code = %v, want InvalidArgument", status.Code(err))
	}
}

func TestAuditListRequiresAuthentication(t *testing.T) {
	s := &server{}
	if _, err := s.List(context.Background(), &auditv1.ListAuditRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("code = %v, want Unauthenticated", status.Code(err))
	}
}

func TestClampLimit(t *testing.T) {
	cases := []struct {
		in, want int32
	}{
		{0, 100}, {-5, 100}, {1, 1}, {100, 100}, {1000, 1000}, {5000, 1000},
	}
	for _, tc := range cases {
		if got := clampLimit(tc.in); got != tc.want {
			t.Errorf("clampLimit(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}
