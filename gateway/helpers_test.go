package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"filevault/pkg/auth"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func issueForTest(t *testing.T) string {
	t.Helper()
	tok, err := auth.IssueToken("gate-test", "user-42", "tester", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestHTTPStatusMapping(t *testing.T) {
	cases := map[codes.Code]int{
		codes.OK:                 http.StatusOK,
		codes.InvalidArgument:    http.StatusBadRequest,
		codes.Unauthenticated:    http.StatusUnauthorized,
		codes.PermissionDenied:   http.StatusForbidden,
		codes.NotFound:           http.StatusNotFound,
		codes.AlreadyExists:      http.StatusConflict,
		codes.FailedPrecondition: http.StatusConflict,
		codes.Internal:           http.StatusInternalServerError,
	}
	for code, want := range cases {
		err := status.Error(code, "x")
		if got := httpStatus(err); got != want {
			t.Errorf("httpStatus(%v) = %d, want %d", code, got, want)
		}
	}
	if got := httpStatus(context.Canceled); got != http.StatusInternalServerError {
		t.Errorf("non-grpc error = %d, want 500", got)
	}
}

func TestAuthHandlerRejectsMissingToken(t *testing.T) {
	g := &gateway{}
	h := g.authHandler(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, "/api/me", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("code = %d, want 401", rec.Code)
	}
}

func TestAuthHandlerAcceptsValidToken(t *testing.T) {
	os.Setenv("JWT_SECRET", "gate-test")
	defer os.Unsetenv("JWT_SECRET")

	issued := issueForTest(t)
	g := &gateway{}
	var gotUser string
	h := g.authHandler(func(w http.ResponseWriter, r *http.Request) {
		gotUser, _ = r.Context().Value(keyUserID).(string)
		w.WriteHeader(http.StatusOK)
	})
	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req.Header.Set("Authorization", "Bearer "+issued)
	rec := httptest.NewRecorder()
	h(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d, want 200", rec.Code)
	}
	if gotUser == "" {
		t.Fatal("user id not attached to context")
	}
}

func TestStaticRejectsPathTraversal(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html></html>"), 0o644) //nolint:errcheck
	g := &gateway{frontend: dir}

	for _, path := range []string{"/../secret", "/../../etc/passwd"} {
		rec := httptest.NewRecorder()
		g.handleStatic(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code == http.StatusOK && rec.Body.Len() > 0 &&
			rec.Header().Get("Content-Type") == "text/html; charset=utf-8" &&
			len(rec.Body.Bytes()) > 20 {
			t.Errorf("path %s may have escaped the frontend dir", path)
		}
	}
}

func TestStaticSendsNoCache(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "app.js"), []byte("console.log(1)"), 0o644) //nolint:errcheck
	g := &gateway{frontend: dir}

	rec := httptest.NewRecorder()
	g.handleStatic(rec, httptest.NewRequest(http.MethodGet, "/app.js", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("Cache-Control = %q, want no-cache", got)
	}
}
