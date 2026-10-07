// Package actor carries the authenticated identity through contexts.
package actor

import "context"

// Actor is the authenticated caller of an RPC: either an end user
// (identified by a JWT) or an internal service (authenticated with
// the shared service token).
type Actor struct {
	ID       string
	Username string
	Service  string
}

// IsService reports whether the actor is an internal service.
func (a Actor) IsService() bool { return a.Service != "" }

type ctxKey struct{}

// With attaches an actor to the context.
func With(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, ctxKey{}, a)
}

// From extracts the actor from the context.
func From(ctx context.Context) (Actor, bool) {
	a, ok := ctx.Value(ctxKey{}).(Actor)
	return a, ok
}
