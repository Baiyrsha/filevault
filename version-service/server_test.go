package main

import (
	"context"
	"testing"

	versionv1 "filevault/gen/version/v1"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestVersionRPCAuthRequired(t *testing.T) {
	s := &server{}
	ctx := context.Background()

	if _, err := s.GetHistory(ctx, &versionv1.GetHistoryRequest{FileId: "f1"}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("GetHistory: code = %v, want Unauthenticated", status.Code(err))
	}
	if _, err := s.GetVersion(ctx, &versionv1.GetVersionRequest{FileId: "f1", Number: 1}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("GetVersion: code = %v, want Unauthenticated", status.Code(err))
	}
	if _, err := s.CompareVersions(ctx, &versionv1.CompareVersionsRequest{FileId: "f1", From: 1, To: 2}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("CompareVersions: code = %v, want Unauthenticated", status.Code(err))
	}
	if _, err := s.RevertToVersion(ctx, &versionv1.RevertToVersionRequest{FileId: "f1", Version: 1}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("RevertToVersion: code = %v, want Unauthenticated", status.Code(err))
	}
}

func TestBuildDiffRejectsBinary(t *testing.T) {
	if _, err := buildDiff([]byte{0xff, 0xfe, 0x00}, []byte("text\n")); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("code = %v, want InvalidArgument", status.Code(err))
	}
}

func TestBuildDiffIdentical(t *testing.T) {
	resp, err := buildDiff([]byte("a\nb\nc\n"), []byte("a\nb\nc\n"))
	if err != nil {
		t.Fatalf("buildDiff: %v", err)
	}
	if resp.Additions != 0 || resp.Deletions != 0 {
		t.Fatalf("additions=%d deletions=%d, want 0/0", resp.Additions, resp.Deletions)
	}
}

func TestBuildDiffChanged(t *testing.T) {
	resp, err := buildDiff([]byte("line one\nline two\n"), []byte("line one\nline two edited\nline three\n"))
	if err != nil {
		t.Fatalf("buildDiff: %v", err)
	}
	if resp.Additions == 0 {
		t.Fatalf("expected additions > 0, got %+v", resp)
	}
	if len(resp.Lines) == 0 {
		t.Fatal("expected diff lines")
	}
}
