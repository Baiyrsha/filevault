// Package audit is a thin client for the Audit and Logging Service.
package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	auditv1 "filevault/gen/audit/v1"
	"filevault/pkg/grpcutil"
	"filevault/pkg/middleware"

	"google.golang.org/grpc"
)

// Client records immutable audit entries.
type Client struct {
	conn   *grpc.ClientConn
	client auditv1.AuditServiceClient
}

// Dial connects to the audit service.
func Dial(addr string) (*Client, error) {
	conn, err := grpcutil.Dial(addr)
	if err != nil {
		return nil, err
	}
	return &Client{conn: conn, client: auditv1.NewAuditServiceClient(conn)}, nil
}

// Close releases the connection.
func (c *Client) Close() error { return c.conn.Close() }

// Log appends an audit entry. It authenticates as an internal service and
// returns any error so callers can decide whether a failure is fatal.
func (c *Client) Log(ctx context.Context, actorID, actorName, action, resourceType, resourceID string, detail any) error {
	body := "{}"
	if detail != nil {
		b, err := json.Marshal(detail)
		if err != nil {
			return fmt.Errorf("audit: marshal detail: %w", err)
		}
		body = string(b)
	}
	ctx = middleware.WithServiceIdentity(ctx, "audit-service")
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	_, err := c.client.Log(ctx, &auditv1.LogRequest{
		ActorId:      actorID,
		ActorName:    actorName,
		Action:       action,
		ResourceType: resourceType,
		ResourceId:   resourceID,
		Detail:       body,
	})
	return err
}

// MustLog logs the action and ignores the error, for call sites where the
// audit trail must not break the operation.
func (c *Client) MustLog(ctx context.Context, actorID, actorName, action, resourceType, resourceID string, detail any) {
	_ = c.Log(ctx, actorID, actorName, action, resourceType, resourceID, detail)
}
