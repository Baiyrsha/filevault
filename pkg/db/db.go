package db

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	"filevault/pkg/config"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Open connects to PostgreSQL, retrying until the context is cancelled.
// Services start in parallel with the database, so a retry loop keeps
// container startup order-independent.
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	// Only override the pool size when explicitly configured via env; this
	// leaves a pool_max_conns value in the DSN in effect.
	if n, err := strconv.Atoi(os.Getenv("DB_MAX_CONNS")); err == nil && n > 0 {
		cfg.MaxConns = int32(n)
	}
	cfg.MaxConnLifetime = config.GetDuration("DB_MAX_CONN_LIFETIME", time.Hour)
	cfg.MaxConnIdleTime = config.GetDuration("DB_MAX_CONN_IDLE_TIME", 30*time.Minute)

	var lastErr error
	for attempt := 1; ; attempt++ {
		pool, err := pgxpool.NewWithConfig(ctx, cfg)
		if err == nil {
			pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			err = pool.Ping(pingCtx)
			cancel()
			if err == nil {
				return pool, nil
			}
			pool.Close()
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("connect to database: %w (last error: %v)", ctx.Err(), lastErr)
		case <-time.After(2 * time.Second):
		}
	}
}
