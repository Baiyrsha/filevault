package middleware

import (
	"context"
	"time"

	"filevault/pkg/logging"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// mdRequestID is the gRPC metadata key that carries the request/correlation id.
const mdRequestID = "x-request-id"

// UnaryServerLoggingInterceptor assigns (or continues) a request id, stores it
// in the context for downstream use and emits one structured log line per RPC
// with the method, resulting status code and duration. It must sit outermost
// so authentication failures are logged too.
func UnaryServerLoggingInterceptor() grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		id := ""
		if md, ok := metadata.FromIncomingContext(ctx); ok {
			id = first(md, mdRequestID)
		}
		if id == "" {
			id = logging.NewID()
		}
		ctx = logging.WithRequestID(ctx, id)

		start := time.Now()
		resp, err := handler(ctx, req)
		logging.From(ctx).Info("rpc",
			"method", info.FullMethod,
			"code", status.Code(err).String(),
			"duration_ms", time.Since(start).Milliseconds(),
		)
		return resp, err
	}
}
