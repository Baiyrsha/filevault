package db

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// advisoryLockKey avoids duplicate migrations when several services start
// against the same database at the same time.
const advisoryLockKey int64 = 0x4656_4c54 // "FVLT"

// Migrate applies all embedded migrations that have not been applied yet.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire connection: %w", err)
	}
	defer conn.Release()

	// Bound how long we wait for the migration lock so a stuck peer cannot
	// hang service startup forever.
	if _, err := conn.Exec(ctx, "SET lock_timeout = '30s'"); err != nil {
		return fmt.Errorf("set lock_timeout: %w", err)
	}
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", advisoryLockKey); err != nil {
		return fmt.Errorf("advisory lock: %w", err)
	}
	defer conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", advisoryLockKey) //nolint:errcheck

	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INT PRIMARY KEY,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT now(),
		checksum TEXT
	)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}
	if _, err := conn.Exec(ctx,
		"ALTER TABLE schema_migrations ADD COLUMN IF NOT EXISTS checksum TEXT"); err != nil {
		return fmt.Errorf("add checksum column: %w", err)
	}

	entries, err := fs.Glob(migrationsFS, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(entries)

	for _, name := range entries {
		version, err := versionFromFilename(name)
		if err != nil {
			return err
		}
		body, err := migrationsFS.ReadFile(name)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(body)
		checksum := hex.EncodeToString(sum[:])

		var stored pgtype.Text
		err = conn.QueryRow(ctx,
			"SELECT checksum FROM schema_migrations WHERE version=$1", version,
		).Scan(&stored)
		switch {
		case err == nil:
			// A legacy row (applied before the checksum column existed) has a
			// NULL checksum; backfill it so future tampering is still caught.
			if !stored.Valid || stored.String == "" {
				if _, err := conn.Exec(ctx,
					"UPDATE schema_migrations SET checksum=$1 WHERE version=$2", checksum, version,
				); err != nil {
					return fmt.Errorf("backfill checksum for migration %d: %w", version, err)
				}
				continue
			}
			if stored.String != checksum {
				return fmt.Errorf("migration %d already applied but its contents changed", version)
			}
			continue
		case errors.Is(err, pgx.ErrNoRows):
			// Not applied yet; fall through.
		default:
			return fmt.Errorf("check migration %d: %w", version, err)
		}

		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(body)); err != nil {
			tx.Rollback(ctx) //nolint:errcheck
			return fmt.Errorf("apply %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx,
			"INSERT INTO schema_migrations (version, checksum) VALUES ($1, $2)", version, checksum,
		); err != nil {
			tx.Rollback(ctx) //nolint:errcheck
			return fmt.Errorf("record %s: %w", name, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

func versionFromFilename(name string) (int, error) {
	base := name
	if i := strings.LastIndexByte(base, '/'); i >= 0 {
		base = base[i+1:]
	}
	parts := strings.SplitN(base, "_", 2)
	if len(parts) == 0 {
		return 0, fmt.Errorf("invalid migration filename %q", name)
	}
	v, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, fmt.Errorf("invalid migration filename %q: %w", name, err)
	}
	return v, nil
}
