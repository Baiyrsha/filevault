// Package grpcutil centralises gRPC server/client wiring: message size
// limits (file contents travel as bytes) and client construction.
package grpcutil

import (
	"filevault/pkg/middleware"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// MaxMsgSize bounds file payloads in both directions. It is deliberately a
// little larger than the gateway's HTTP upload cap so that a maximum-size
// upload still fits once protobuf framing and other request fields are added.
const MaxMsgSize = 72 << 20 // 72 MiB

// ServerOptions returns standard server options for every service.
func ServerOptions(extra ...grpc.ServerOption) []grpc.ServerOption {
	opts := []grpc.ServerOption{
		grpc.MaxRecvMsgSize(MaxMsgSize),
		grpc.MaxSendMsgSize(MaxMsgSize),
	}
	return append(opts, extra...)
}

// Dial creates a client connection with identity propagation and size limits.
func Dial(addr string) (*grpc.ClientConn, error) {
	return grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(
			grpc.MaxCallRecvMsgSize(MaxMsgSize),
			grpc.MaxCallSendMsgSize(MaxMsgSize),
		),
		grpc.WithChainUnaryInterceptor(middleware.UnaryClientInterceptor()),
	)
}
