package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	filev1 "filevault/gen/file/v1"
	"filevault/pkg/actor"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func userCtx() context.Context {
	return actor.With(context.Background(), actor.Actor{ID: "u1", Username: "alice"})
}

func TestUploadFileValidation(t *testing.T) {
	s := &server{}

	if _, err := s.UploadFile(context.Background(), &filev1.UploadFileRequest{Name: "ok"}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("no actor: code = %v, want Unauthenticated", status.Code(err))
	}

	cases := []struct {
		name string
		req  *filev1.UploadFileRequest
		want codes.Code
	}{
		{"empty name", &filev1.UploadFileRequest{Name: "   "}, codes.InvalidArgument},
		{"too long", &filev1.UploadFileRequest{Name: strings.Repeat("a", 256)}, codes.InvalidArgument},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := s.UploadFile(userCtx(), tc.req); status.Code(err) != tc.want {
				t.Fatalf("code = %v, want %v", status.Code(err), tc.want)
			}
		})
	}

	svc := actor.With(context.Background(), actor.Actor{Service: "file-service"})
	if _, err := s.UploadFile(svc, &filev1.UploadFileRequest{Name: "ok"}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("service actor: code = %v, want PermissionDenied", status.Code(err))
	}
}

func TestCommitEditValidation(t *testing.T) {
	s := &server{}

	if _, err := s.CommitEdit(context.Background(), &filev1.CommitEditRequest{FileId: "f1"}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("no actor: code = %v, want Unauthenticated", status.Code(err))
	}
	if _, err := s.CommitEdit(userCtx(), &filev1.CommitEditRequest{}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("no file id: code = %v, want InvalidArgument", status.Code(err))
	}
	svc := actor.With(context.Background(), actor.Actor{Service: "file-service"})
	if _, err := s.CommitEdit(svc, &filev1.CommitEditRequest{FileId: "f1"}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("service actor: code = %v, want PermissionDenied", status.Code(err))
	}
}

func TestReadPathsRequireActor(t *testing.T) {
	s := &server{}
	ctx := context.Background()
	if _, err := s.GetFile(ctx, &filev1.GetFileRequest{FileId: "f1"}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("GetFile: code = %v, want Unauthenticated", status.Code(err))
	}
	if _, err := s.DownloadFile(ctx, &filev1.DownloadFileRequest{FileId: "f1"}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("DownloadFile: code = %v, want Unauthenticated", status.Code(err))
	}
	if _, err := s.DeleteFile(ctx, &filev1.DeleteFileRequest{FileId: "f1"}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("DeleteFile: code = %v, want Unauthenticated", status.Code(err))
	}
	if _, err := s.ListFiles(ctx, &filev1.ListFilesRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("ListFiles: code = %v, want Unauthenticated", status.Code(err))
	}
}

func TestActorHelpers(t *testing.T) {
	if actorID(userCtx()) != "u1" || actorName(userCtx()) != "alice" {
		t.Fatalf("actor helpers returned %q/%q", actorID(userCtx()), actorName(userCtx()))
	}
	if actorID(context.Background()) != "" || actorName(context.Background()) != "" {
		t.Fatal("actor helpers should return empty values without an actor")
	}
}

type fakeFileRow struct{ m *filev1.FileMetadata }

func (f fakeFileRow) Scan(dest ...any) error {
	*(dest[0].(*string)) = f.m.Id
	*(dest[1].(*string)) = f.m.Name
	*(dest[2].(*string)) = f.m.OwnerId
	*(dest[3].(*string)) = f.m.OwnerName
	*(dest[4].(*string)) = f.m.TeamId
	*(dest[5].(*int32)) = f.m.CurrentVersion
	*(dest[6].(*string)) = f.m.ContentHash
	*(dest[7].(*int64)) = f.m.SizeBytes
	*(dest[8].(*string)) = f.m.MimeType
	*(dest[9].(*int64)) = f.m.CreatedAtUnix
	*(dest[10].(*int64)) = f.m.UpdatedAtUnix
	return nil
}

func TestScanFile(t *testing.T) {
	want := &filev1.FileMetadata{
		Id: "f1", Name: "notes.txt", OwnerId: "u1", OwnerName: "alice",
		CurrentVersion: 3, ContentHash: "abc", SizeBytes: 42, MimeType: "text/plain",
		CreatedAtUnix: 1, UpdatedAtUnix: 2,
	}
	got, err := scanFile(fakeFileRow{m: want})
	if err != nil {
		t.Fatalf("scanFile: %v", err)
	}
	if got.Id != want.Id || got.Name != want.Name || got.CurrentVersion != want.CurrentVersion ||
		got.SizeBytes != want.SizeBytes || got.OwnerName != want.OwnerName {
		t.Fatalf("scanFile = {id:%s name:%s version:%d size:%d owner:%s}, want {id:%s name:%s version:%d size:%d owner:%s}",
			got.Id, got.Name, got.CurrentVersion, got.SizeBytes, got.OwnerName,
			want.Id, want.Name, want.CurrentVersion, want.SizeBytes, want.OwnerName)
	}
}

type errRow struct{}

func (errRow) Scan(...any) error { return errors.New("boom") }

func TestScanFilePropagatesError(t *testing.T) {
	if _, err := scanFile(errRow{}); err == nil {
		t.Fatal("scanFile should propagate the scanner error")
	}
}
