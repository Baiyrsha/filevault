// Audit and Logging Service: appends immutable action records and serves
// the trail for authorised queries.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"

	auditv1 "filevault/gen/audit/v1"
	"filevault/pkg/actor"
	"filevault/pkg/config"
	"filevault/pkg/db"
	"filevault/pkg/grpcutil"
	"filevault/pkg/logging"
	"filevault/pkg/middleware"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"
)

type server struct {
	auditv1.UnimplementedAuditServiceServer
	pool *pgxpool.Pool
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	logging.Init("audit-service")

	addr := config.Get("SERVICE_ADDR", ":50056")
	dsn := config.Get("DATABASE_URL", "postgres://filevault:filevault@localhost:5432/filevault?sslmode=disable")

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

	srv := grpc.NewServer(grpcutil.ServerOptions(
		grpc.ChainUnaryInterceptor(
			middleware.UnaryServerLoggingInterceptor(),
			middleware.UnaryServerInterceptor("audit-service"),
		),
	)...)
	auditv1.RegisterAuditServiceServer(srv, &server{pool: pool})
	healthpb.RegisterHealthServer(srv, health.NewServer())

	lis, err := net.Listen("tcp", addr)
	if err != nil {
		slog.Error("listen failed", "addr", addr, "error", err)
		os.Exit(1)
	}
	slog.Info("audit-service listening", "addr", addr)
	go func() {
		<-ctx.Done()
		srv.GracefulStop()
	}()
	if err := srv.Serve(lis); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		slog.Error("serve failed", "error", err)
		os.Exit(1)
	}
}

func (s *server) Log(ctx context.Context, req *auditv1.LogRequest) (*auditv1.LogResponse, error) {
	a, ok := actor.From(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing credentials")
	}
	// Only internal services may write audit entries; otherwise any user
	// could forge an entry attributing an action to someone else.
	if !a.IsService() {
		return nil, status.Error(codes.PermissionDenied, "audit writes are an internal service operation")
	}
	if req.Action == "" {
		return nil, status.Error(codes.InvalidArgument, "action is required")
	}
	detail := req.Detail
	if detail == "" {
		detail = "{}"
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO audit_logs (actor_id, actor_name, action, resource_type, resource_id, detail)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		req.ActorId, req.ActorName, req.Action, req.ResourceType, req.ResourceId, detail)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "append audit entry: %v", err)
	}
	return &auditv1.LogResponse{Recorded: true}, nil
}

func (s *server) List(ctx context.Context, req *auditv1.ListAuditRequest) (*auditv1.ListAuditResponse, error) {
	a, ok := actor.From(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing credentials")
	}
	actorFilter := req.ActorId
	// End users can only read their own trail; internal services may query
	// the full log.
	if !a.IsService() {
		actorFilter = a.ID
	}

	limit := clampLimit(req.Limit)

	rows, err := s.pool.Query(ctx, `
		SELECT id, actor_id, actor_name, action, resource_type, resource_id, detail,
		       EXTRACT(EPOCH FROM at)::bigint
		FROM audit_logs
		WHERE ($1 = '' OR actor_id = $1)
		  AND ($2 = '' OR action = $2)
		  AND ($3 = '' OR resource_id = $3)
		ORDER BY id DESC
		LIMIT $4`, actorFilter, req.Action, req.ResourceId, limit)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "query audit log: %v", err)
	}
	defer rows.Close()

	resp := &auditv1.ListAuditResponse{}
	for rows.Next() {
		e := &auditv1.AuditEntry{}
		if err := rows.Scan(&e.Id, &e.ActorId, &e.ActorName, &e.Action, &e.ResourceType,
			&e.ResourceId, &e.Detail, &e.AtUnix); err != nil {
			return nil, status.Errorf(codes.Internal, "scan audit entry: %v", err)
		}
		resp.Entries = append(resp.Entries, e)
	}
	return resp, rows.Err()
}

// clampLimit applies the audit listing page bounds.
func clampLimit(n int32) int32 {
	if n <= 0 {
		return 100
	}
	if n > 1000 {
		return 1000
	}
	return n
}
