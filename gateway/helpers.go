package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"filevault/pkg/auth"
	"filevault/pkg/middleware"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func envJWTSecret() string { return os.Getenv("JWT_SECRET") }

type ctxKey int

const (
	keyToken ctxKey = iota
	keyUserID
	keyUsername
)

// authHandler wraps an API handler with JWT authentication.
func (g *gateway) authHandler(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Get("Authorization")
		if !strings.HasPrefix(strings.ToLower(h), "bearer ") {
			writeError(w, http.StatusUnauthorized, "missing bearer token")
			return
		}
		token := strings.TrimSpace(h[len("bearer "):])
		userID, username, err := auth.ParseToken(envJWTSecret(), token)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "invalid or expired token")
			return
		}
		ctx := context.WithValue(r.Context(), keyToken, token)
		ctx = context.WithValue(ctx, keyUserID, userID)
		ctx = context.WithValue(ctx, keyUsername, username)
		next(w, r.WithContext(ctx))
	}
}

// svcCtx returns the request context with the caller's JWT attached for
// outgoing gRPC calls.
func svcCtx(r *http.Request) context.Context {
	token, _ := r.Context().Value(keyToken).(string)
	return middleware.WithUserToken(r.Context(), token)
}

func actorFrom(r *http.Request) (id, username string) {
	id, _ = r.Context().Value(keyUserID).(string)
	username, _ = r.Context().Value(keyUsername).(string)
	return id, username
}

const maxUploadSize = 64 << 20 // 64 MiB

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": msg})
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	body := http.MaxBytesReader(w, r.Body, 1<<20)
	defer body.Close()
	if err := json.NewDecoder(body).Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}

// httpStatus maps gRPC status codes onto HTTP responses.
func httpStatus(err error) int {
	switch status.Code(err) {
	case codes.OK:
		return http.StatusOK
	case codes.InvalidArgument:
		return http.StatusBadRequest
	case codes.Unauthenticated:
		return http.StatusUnauthorized
	case codes.PermissionDenied:
		return http.StatusForbidden
	case codes.NotFound:
		return http.StatusNotFound
	case codes.AlreadyExists, codes.FailedPrecondition, codes.Aborted:
		return http.StatusConflict
	case codes.ResourceExhausted:
		return http.StatusRequestEntityTooLarge
	default:
		return http.StatusInternalServerError
	}
}

// writeGRPCErr renders a gRPC error as a JSON HTTP error.
func writeGRPCErr(w http.ResponseWriter, err error) {
	code := httpStatus(err)
	msg := status.Convert(err).Message()
	if code == http.StatusInternalServerError {
		slog.Error("grpc call failed", "code", status.Code(err).String(), "error", err)
		msg = "internal error"
	}
	writeError(w, code, msg)
}
