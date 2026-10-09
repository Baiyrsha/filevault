// Package perm performs fine-grained authorisation checks against the
// Team Collaboration Service before a service touches file content.
package perm

import (
	"context"
	"fmt"
	"time"

	teamv1 "filevault/gen/team/v1"
	"filevault/pkg/actor"
	"filevault/pkg/middleware"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// checkTimeout bounds how long an authorisation check may take so a hung
// team-service cannot pin request-handling goroutines indefinitely.
const checkTimeout = 5 * time.Second

// Checker requires the caller to hold the given action on a file.
type Checker struct {
	teams teamv1.TeamServiceClient
}

// NewChecker builds a Checker over an existing team-service connection.
func NewChecker(conn *grpc.ClientConn) *Checker {
	return &Checker{teams: teamv1.NewTeamServiceClient(conn)}
}

// Require returns nil when the actor may perform action
// (read, edit or admin) on fileID; otherwise a gRPC error.
// Internal service actors are trusted.
func (c *Checker) Require(ctx context.Context, fileID, action string) error {
	a, ok := actor.From(ctx)
	if !ok {
		return status.Error(codes.Unauthenticated, "no authenticated actor")
	}
	if a.IsService() {
		return nil
	}
	ctx = middleware.WithServiceIdentity(ctx, "perm-checker")
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	resp, err := c.teams.CheckAccess(ctx, &teamv1.CheckAccessRequest{
		UserId: a.ID,
		FileId: fileID,
		Action: action,
	})
	if err != nil {
		// Preserve the status code (NotFound, InvalidArgument, Unavailable)
		// raised by team-service instead of flattening everything to Internal.
		return err
	}
	if resp == nil {
		return status.Error(codes.Internal, "access check returned no response")
	}
	if !resp.Allowed {
		reason := resp.Reason
		if reason == "file not found" {
			return status.Error(codes.NotFound, "file not found")
		}
		if reason == "" {
			reason = fmt.Sprintf("action %q not permitted", action)
		}
		return status.Error(codes.PermissionDenied, reason)
	}
	return nil
}
