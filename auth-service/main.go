// Authentication Service: registration, login and token-based authentication.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"

	authv1 "filevault/gen/auth/v1"
	"filevault/pkg/audit"
	"filevault/pkg/config"
	"filevault/pkg/db"
	"filevault/pkg/grpcutil"
	"filevault/pkg/logging"
	"filevault/pkg/middleware"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	logging.Init("auth-service")

	addr := config.Get("SERVICE_ADDR", ":50051")
	dsn := config.Get("DATABASE_URL", "postgres://filevault:filevault@localhost:5432/filevault?sslmode=disable")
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

	auditClient, err := audit.Dial(auditAddr)
	if err != nil {
		slog.Error("audit dial failed", "error", err)
		os.Exit(1)
	}
	defer auditClient.Close()

	srv := grpc.NewServer(grpcutil.ServerOptions(
		grpc.ChainUnaryInterceptor(
			middleware.UnaryServerLoggingInterceptor(),
			middleware.UnaryServerInterceptor(
				"auth-service",
				"/auth.v1.AuthService/Register",
				"/auth.v1.AuthService/Login",
			),
		),
	)...)
	authv1.RegisterAuthServiceServer(srv, newServer(pool, auditClient, config.Get("AUTH_TOKEN_TTL", "24h")))
	healthpb.RegisterHealthServer(srv, health.NewServer())

	lis, err := net.Listen("tcp", addr)
	if err != nil {
		slog.Error("listen failed", "addr", addr, "error", err)
		os.Exit(1)
	}
	slog.Info("auth-service listening", "addr", addr)
	go func() {
		<-ctx.Done()
		srv.GracefulStop()
	}()
	if err := srv.Serve(lis); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		slog.Error("serve failed", "error", err)
		os.Exit(1)
	}
}
