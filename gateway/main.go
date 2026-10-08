// API Gateway: terminates HTTP/JSON for the frontend and fans out to the
// gRPC microservices, forwarding the caller's JWT on every call.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	auditv1 "filevault/gen/audit/v1"
	authv1 "filevault/gen/auth/v1"
	conflictv1 "filevault/gen/conflict/v1"
	filev1 "filevault/gen/file/v1"
	teamv1 "filevault/gen/team/v1"
	versionv1 "filevault/gen/version/v1"
	"filevault/pkg/config"
	"filevault/pkg/grpcutil"

	"google.golang.org/grpc"
)

const shutdownTimeout = 10 * time.Second

type gateway struct {
	auth      authv1.AuthServiceClient
	files     filev1.FileServiceClient
	versions  versionv1.VersionServiceClient
	teams     teamv1.TeamServiceClient
	conflicts conflictv1.ConflictServiceClient
	audit     auditv1.AuditServiceClient
	frontend  string

	conns []*grpc.ClientConn
}

func (g *gateway) dial(name, envKey, def string) *grpc.ClientConn {
	conn, err := grpcutil.Dial(config.Get(envKey, def))
	if err != nil {
		slog.Error("dial failed", "service", name, "error", err)
		os.Exit(1)
	}
	g.conns = append(g.conns, conn)
	return conn
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	addr := config.Get("GATEWAY_ADDR", ":8080")
	g := &gateway{frontend: config.Get("FRONTEND_DIR", "./frontend")}

	g.auth = authv1.NewAuthServiceClient(g.dial("auth", "AUTH_SERVICE_ADDR", "localhost:50051"))
	g.files = filev1.NewFileServiceClient(g.dial("file", "FILE_SERVICE_ADDR", "localhost:50052"))
	g.versions = versionv1.NewVersionServiceClient(g.dial("version", "VERSION_SERVICE_ADDR", "localhost:50053"))
	g.teams = teamv1.NewTeamServiceClient(g.dial("team", "TEAM_SERVICE_ADDR", "localhost:50054"))
	g.conflicts = conflictv1.NewConflictServiceClient(g.dial("conflict", "CONFLICT_SERVICE_ADDR", "localhost:50055"))
	g.audit = auditv1.NewAuditServiceClient(g.dial("audit", "AUDIT_SERVICE_ADDR", "localhost:50056"))
	defer func() {
		for _, c := range g.conns {
			c.Close() //nolint:errcheck
		}
	}()

	mux := http.NewServeMux()
	g.routes(mux)

	srv := &http.Server{Addr: addr, Handler: mux}
	go func() {
		<-ctx.Done()
		shCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		srv.Shutdown(shCtx) //nolint:errcheck
	}()
	slog.Info("gateway listening", "addr", addr)
	publicURL := config.Get("GATEWAY_PUBLIC_URL", "http://localhost"+addr)
	slog.Info("TeamVault UI ready", "open", publicURL)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("serve failed", "error", err)
		os.Exit(1)
	}
}
