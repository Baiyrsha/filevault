// File Management Service: uploads, content-addressable storage,
// metadata and optimistic-concurrency commits.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"

	conflictv1 "filevault/gen/conflict/v1"
	filev1 "filevault/gen/file/v1"
	"filevault/pkg/audit"
	"filevault/pkg/config"
	"filevault/pkg/db"
	"filevault/pkg/grpcutil"
	"filevault/pkg/logging"
	"filevault/pkg/middleware"
	"filevault/pkg/perm"
	"filevault/pkg/storage"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	logging.Init("file-service")

	addr := config.Get("SERVICE_ADDR", ":50052")
	dsn := config.Get("DATABASE_URL", "postgres://filevault:filevault@localhost:5432/filevault?sslmode=disable")
	storageDir := config.Get("STORAGE_DIR", "./storage")
	teamAddr := config.Get("TEAM_SERVICE_ADDR", "localhost:50054")
	conflictAddr := config.Get("CONFLICT_SERVICE_ADDR", "localhost:50055")
	auditAddr := config.Get("AUDIT_SERVICE_ADDR", "localhost:50056")

	pool, err := db.Open(ctx, dsn)
	if err != nil {
		slog.Error("database unavailable", "error", err)
		os.Exit(1)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		slog.Error("migrations failed", "error", err)
		os.Exit(1)
	}

	storeKey, err := storage.EncryptionKeyFromEnv()
	if err != nil {
		slog.Error("storage encryption key invalid", "error", err)
		os.Exit(1)
	}
	store, err := storage.New(storageDir, storage.WithEncryptionKey(storeKey))
	if err != nil {
		slog.Error("storage unavailable", "error", err)
		os.Exit(1)
	}
	auditClient, err := audit.Dial(auditAddr)
	if err != nil {
		slog.Error("audit dial failed", "error", err)
		os.Exit(1)
	}
	defer auditClient.Close()
	teamConn, err := grpcutil.Dial(teamAddr)
	if err != nil {
		slog.Error("team dial failed", "error", err)
		os.Exit(1)
	}
	defer teamConn.Close()
	conflictConn, err := grpcutil.Dial(conflictAddr)
	if err != nil {
		slog.Error("conflict dial failed", "error", err)
		os.Exit(1)
	}
	defer conflictConn.Close()

	srv := grpc.NewServer(grpcutil.ServerOptions(
		grpc.ChainUnaryInterceptor(
			middleware.UnaryServerLoggingInterceptor(),
			middleware.UnaryServerInterceptor("file-service"),
		),
	)...)
	filev1.RegisterFileServiceServer(srv, &server{
		pool:     pool,
		store:    store,
		audit:    auditClient,
		perm:     perm.NewChecker(teamConn),
		conflict: conflictv1.NewConflictServiceClient(conflictConn),
	})
	healthpb.RegisterHealthServer(srv, health.NewServer())

	lis, err := net.Listen("tcp", addr)
	if err != nil {
		slog.Error("listen failed", "addr", addr, "error", err)
		os.Exit(1)
	}
	slog.Info("file-service listening", "addr", addr)
	go func() {
		<-ctx.Done()
		srv.GracefulStop()
	}()
	if err := srv.Serve(lis); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		slog.Error("serve failed", "error", err)
		os.Exit(1)
	}
}
