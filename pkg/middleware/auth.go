// Package middleware provides gRPC interceptors that authenticate callers
// (JWT bearer tokens or the shared internal service token) and propagate
// identity across service boundaries.
package middleware

import (
	"context"
	"crypto/subtle"
	"os"
	"strings"

	"filevault/pkg/actor"
	"filevault/pkg/logging"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const (
	mdAuthorization  = "authorization"
	mdServiceToken   = "x-service-token"
	mdServiceName    = "x-service-name"
	bearerPrefix     = "Bearer "
)

// UnaryServerInterceptor authenticates every RPC except the exempt methods
// (registration and login) and stores the resulting Actor in the context.
func UnaryServerInterceptor(serviceName string, exempt ...string) grpc.UnaryServerInterceptor {
	exemptSet := make(map[string]bool, len(exempt))
	for _, m := range exempt {
		exemptSet[m] = true
	}
	return func(
		ctx context.Context,
		req any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		md, _ := metadata.FromIncomingContext(ctx)

		if tok := first(md, mdServiceToken); tok != "" && serviceTokenValid(tok) {
			name := first(md, mdServiceName)
			if name == "" {
				name = "service"
			}
			return handler(actor.With(ctx, actor.Actor{Service: name}), req)
		}

		if tok := bearerToken(first(md, mdAuthorization)); tok != "" {
			userID, username, err := parseFromEnv(tok)
			if err == nil {
				return handler(actor.With(ctx, actor.Actor{ID: userID, Username: username}), req)
			}
		}

		if exemptSet[info.FullMethod] {
			return handler(ctx, req)
		}
		return nil, status.Error(codes.Unauthenticated, "missing or invalid credentials")
	}
}

// UnaryClientInterceptor copies inbound metadata (the caller's JWT or the
// service token) onto outgoing calls so identity flows across services.
func UnaryClientInterceptor() grpc.UnaryClientInterceptor {
	return func(
		ctx context.Context,
		method string,
		req, reply any,
		cc *grpc.ClientConn,
		invoker grpc.UnaryInvoker,
		opts ...grpc.CallOption,
	) error {
		if md, ok := metadata.FromIncomingContext(ctx); ok {
			for _, k := range []string{mdAuthorization, mdServiceToken, mdServiceName} {
				if v := md.Get(k); len(v) > 0 {
					ctx = metadata.AppendToOutgoingContext(ctx, k, v[0])
				}
			}
		}
		// Continue the request/correlation id across service boundaries.
		if id := logging.RequestID(ctx); id != "" {
			ctx = metadata.AppendToOutgoingContext(ctx, mdRequestID, id)
		}
		return invoker(ctx, method, req, reply, cc, opts...)
	}
}

// WithUserToken attaches a user JWT to outgoing gRPC metadata. Used by the
// gateway, which terminates HTTP authentication.
func WithUserToken(ctx context.Context, token string) context.Context {
	return metadata.AppendToOutgoingContext(ctx, mdAuthorization, bearerPrefix+token)
}

// WithServiceIdentity attaches the shared service credentials to outgoing
// gRPC metadata. Used for service-to-service calls.
func WithServiceIdentity(ctx context.Context, name string) context.Context {
	ctx = metadata.AppendToOutgoingContext(ctx, mdServiceToken, os.Getenv("SERVICE_TOKEN"))
	return metadata.AppendToOutgoingContext(ctx, mdServiceName, name)
}

func first(md metadata.MD, key string) string {
	if v := md.Get(key); len(v) > 0 {
		return v[0]
	}
	return ""
}

func bearerToken(v string) string {
	if len(v) > len(bearerPrefix) && strings.EqualFold(v[:len(bearerPrefix)], bearerPrefix) {
		return v[len(bearerPrefix):]
	}
	return ""
}

func serviceTokenValid(tok string) bool {
	secret := os.Getenv("SERVICE_TOKEN")
	return secret != "" && subtle.ConstantTimeCompare([]byte(tok), []byte(secret)) == 1
}
