# Architecture

## Overview

```
                       ┌──────────────────────────────────────────┐
   browser  ──HTTP──▶  │  gateway :8080 (JWT + static frontend)   │
                       └───┬──────┬──────┬──────┬──────┬──────┬───┘
                           │      │      │      │      │      │
              ┌────────────┘      │      │      │      │      └────────────┐
              ▼                   ▼      ▼      ▼      ▼                   ▼
        ┌────────────┐   ┌─────────┐ ┌─────────┐ ┌──────────┐      ┌──────────────┐
        │ auth :50051│   │file     │ │version  │ │team      │      │conflict :50055│
        │            │   │:50052   │ │:50053   │ │:50054    │      │               │
        └─────┬──────┘   └────┬────┘ └────┬────┘ └────┬─────┘      └──────┬────────┘
              │               │           │           │                  │
              │        ┌──────┴───────────┴───────────┴──────────────────┘
              │        │  service-to-service gRPC (x-service-token)
              ▼        ▼
        ┌──────────────────────┐        ┌──────────────────────────────┐
        │  PostgreSQL (5432)   │        │  content-addressable store   │
        │  migrations + audit  │        │  sha256 → blob (volume)      │
        └──────────────────────┘        └──────────────────────────────┘
                                    audit :50056 (append-only log)
```

All inter-service traffic is gRPC (insecure, internal network). Only the
gateway speaks HTTP/JSON to the outside world.

## Services

| Service       | Port  | Responsibility |
|---------------|-------|----------------|
| auth          | 50051 | Register, Login, ValidateToken, GetUser(ByUsername); bcrypt + JWT |
| file          | 50052 | Upload, CommitEdit (CAS), Get/List/Download/Delete |
| version       | 50053 | History, GetVersion, Compare (line diff), Revert |
| team          | 50054 | Teams, members, per-file permissions, `CheckAccess` |
| conflict      | 50055 | Detect conflicts, three-way merge preview, Resolve |
| audit         | 50056 | Append-only audit trail with per-actor listing |
| gateway       | 8080  | REST API, JWT termination, static frontend |

Each service `main` opens the DB, **runs embedded migrations** (advisory
locked), dials its dependencies lazily (`grpc.NewClient`) and serves a gRPC
health endpoint.

## Shared packages (`pkg/`)

- **db** — pgx pool + `migrations/*.sql` embedded, `AdvisoryLock` so parallel
  service startups are safe
- **auth** — JWT issue/parse (HS256), bcrypt helpers
- **middleware** — server interceptor (user JWT **or** `x-service-token`),
  client interceptor that propagates identity to the next hop; a logging
  interceptor that assigns a request id and emits one JSON log per RPC
- **actor** — authenticated identity on the context (user id/username or
  service name)
- **logging** — JSON `slog` setup + request-id context helpers
- **storage** — content-addressable blob store: `Save` (SHA-256 dedup) and
  `Open`; optional AES-256-GCM encryption at rest; path-traversal hardened
- **diff** — LCS line diff with prefix/suffix trimming
- **perm** — `Require(fileID, action)` → team-service `CheckAccess`
- **audit** — sync log client (3 s timeout, failures never block the op)
- **grpcutil / config** — dial options (72 MiB messages) and env helpers

## Authentication & authorization

1. The gateway validates the bearer JWT (`JWT_SECRET`) and forwards it on
   every gRPC call (`authorization` metadata).
2. Each service's server interceptor resolves the caller to an `actor`:
   a valid `x-service-token` + `x-service-name` makes a **service actor**,
   otherwise the JWT makes a **user actor**. Public methods (register/login)
   are exempt.
3. Authorization is centralized in the team service: `CheckAccess` precedence
   **owner → explicit file grant → team role** (`owner`/`admin` → `admin`,
   `member` → `edit`), with `admin` implying `edit` implying `read`.
4. Service-to-service calls (e.g. file → conflict `Detect`) carry the shared
   `SERVICE_TOKEN`. Commits that create versions are always made **on behalf
   of the requesting user**, whose JWT is propagated automatically, so
   `file_versions.created_by` and permission checks stay user-scoped.

## Data model (PostgreSQL)

- `users`, `teams`, `team_members (role)`
- `files` — metadata, `current_version`, `content_hash`, `is_deleted`
- `file_versions (file_id, version)` **UNIQUE** → optimistic concurrency CAS
- `permissions (file_id, user_id | team_id, role)`
- `conflicts (base_version, current_version, incoming_hash, status, resolution)`
- `audit_logs` — **append-only**; a trigger rejects `UPDATE`/`DELETE`

Migrations live in `pkg/db/migrations/*.sql` and are applied automatically.

## Conflict flow

```
client edit ──POST /files/{id}/edit (multipart, base_version=N)
   │
gateway ──▶ file-service.CommitEdit
   │           ├─ base != current  → FailedPrecondition
   │           │     file-service ─▶ conflict-service.Detect ─▶ conflict row
   │           └─ 409 { conflictId, currentVersion }      (gateway)
   ▼
GET /conflicts/{id}/preview   → dry-run three-way merge
      (base = shared ancestor, current = HEAD, incoming = your bytes)
POST /conflicts/{id}/resolve  → auto_merge | manual | overwrite | keep_current
      auto_merge/manual commit the merged content through file-service,
      retried with a fresh base version (CAS), and mark the conflict resolved
```

`pkg/diff` produces the three-way merge; overlapping changes are kept as
`<<<<<<<` / `=======` / `>>>>>>>` markers the user can fix manually.

## Storage

Blob content is addressed by SHA-256 digest, so identical uploads are stored
once. Versions reference `content_hash`; reverting re-points metadata instead
of copying data. File history, diffs and downloads never mutate blobs.

When `STORAGE_ENCRYPTION_KEY` is set (base64, 32 bytes) blobs are encrypted at
rest with **AES-256-GCM**. The per-object key and nonce are derived
deterministically from the master key and the digest (convergent encryption),
so deduplication keeps working and only the digest's equality is revealed —
which content addressing already exposes. Objects written before encryption was
enabled (no `FVEN1` magic prefix) remain readable, so enabling the key is a
non-breaking rollout; rotate by re-uploading blobs under the new key.

## Observability

Every process installs the same JSON `slog` handler tagged with its service
name (`pkg/logging`). The gateway assigns or honours an incoming `X-Request-ID`,
returns it on the response and forwards it in gRPC metadata; each service's
logging interceptor continues the same id, so a single request can be traced
across the gateway and all six services. Because logs are newline-delimited
JSON, they can be collected centrally (e.g. Docker/Kubernetes log drivers)
without per-service parsing rules.

## Configuration

| Variable | Default | Used by |
|---|---|---|
| `DATABASE_URL` | `postgres://filevault:filevault@localhost:5432/filevault?sslmode=disable` | all DB-backed services |
| `JWT_SECRET` | — (required) | auth, gateway, middleware |
| `SERVICE_TOKEN` | — (required) | all services (internal calls) |
| `STORAGE_ENCRYPTION_KEY` | — (encryption off) | file, version, conflict (base64, 32 bytes) |
| `SERVICE_ADDR` | per service | each service |
| `*_SERVICE_ADDR` | `localhost:5005x` | gateway + dependent services |
| `STORAGE_DIR` | `./storage` | file, version, conflict |
| `GATEWAY_ADDR` | `:8080` | gateway |
| `FRONTEND_DIR` | `./frontend` | gateway |
| `DB_MAX_CONNS` | pgx default | all DB-backed services |
| `DB_MAX_CONN_LIFETIME` / `DB_MAX_CONN_IDLE_TIME` | `1h` / `30m` | all DB-backed services |
| `AUTH_TOKEN_TTL` | `24h` | auth |
| `GATEWAY_PORT` (compose) | `8090` | host port for the gateway |
