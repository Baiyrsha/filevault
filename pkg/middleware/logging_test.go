package middleware

import (
	"context"
	"testing"

	"filevault/pkg/logging"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

func TestLoggingInterceptorGeneratesRequestID(t *testing.T) {
	interceptor := UnaryServerLoggingInterceptor()
	var seen string
	handler := func(ctx context.Context, _ any) (any, error) {
		seen = logging.RequestID(ctx)
		return "ok", nil
	}
	info := &grpc.UnaryServerInfo{FullMethod: "/test.v1.Svc/Method"}

	if _, err := interceptor(context.Background(), nil, info, handler); err != nil {
		t.Fatalf("interceptor: %v", err)
	}
	if seen == "" {
		t.Fatal("handler did not receive a generated request id")
	}
}

func TestLoggingInterceptorPropagatesRequestID(t *testing.T) {
	interceptor := UnaryServerLoggingInterceptor()
	var seen string
	handler := func(ctx context.Context, _ any) (any, error) {
		seen = logging.RequestID(ctx)
		return nil, nil
	}
	info := &grpc.UnaryServerInfo{FullMethod: "/test.v1.Svc/Method"}
	ctx := metadata.NewIncomingContext(context.Background(),
		metadata.Pairs(mdRequestID, "abc-123"))

	if _, err := interceptor(ctx, nil, info, handler); err != nil {
		t.Fatalf("interceptor: %v", err)
	}
	if seen != "abc-123" {
		t.Fatalf("request id = %q, want abc-123", seen)
	}
}

func TestClientInterceptorForwardsRequestID(t *testing.T) {
	interceptor := UnaryClientInterceptor()
	ctx := logging.WithRequestID(context.Background(), "trace-1")
	var got string
	invoker := func(ctx context.Context, _ string, _, _ any, _ *grpc.ClientConn, _ ...grpc.CallOption) error {
		md, _ := metadata.FromOutgoingContext(ctx)
		got = first(md, mdRequestID)
		return nil
	}
	if err := interceptor(ctx, "/test.v1.Svc/Method", nil, nil, nil, invoker); err != nil {
		t.Fatalf("interceptor: %v", err)
	}
	if got != "trace-1" {
		t.Fatalf("outgoing request id = %q, want trace-1", got)
	}
}
