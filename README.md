# Dropbox TeamVault — FileVault

Internal file-sharing system with version control, team permissions,
optimistic-concurrency conflict resolution and immutable audit logging.
Built as **six gRPC microservices** behind a **REST gateway** with a vanilla
HTML/CSS/JS frontend.

## Features

- **Auth service** — registration, login, bcrypt password hashing, HS256 JWTs
- **File service** — content-addressable uploads (SHA-256 dedup), soft delete,
  visibility rules (owner / team / per-file grants)
- **Version service** — full history, line-level diffs, non-destructive revert
- **Team service** — teams, members, roles (`owner` / `admin` / `member`),
  per-file permission grants (`read` / `edit` / `admin`), access checks
- **Conflict service** — optimistic locking (`base_version`), three-way merge
  preview, strategies: `auto_merge`, `manual`, `overwrite`, `keep_current`
- **Audit service** — append-only trail (PostgreSQL trigger enforces
  immutability); every actor sees only their own entries
- **REST gateway** — HTTP/JSON for the frontend, JWT termination, static files
- **Frontend** — file browser, uploads, conflict resolution modal, version
  timeline with diffs, teams and audit views (no build step)

## Quick start (Docker)

```bash
docker compose up --build
# UI: http://localhost:8090
```

The host port is configurable (`GATEWAY_PORT`, default 8090):

```bash
GATEWAY_PORT=8080 docker compose up --build
```

Secrets default to development values; override them for anything real:

```bash
JWT_SECRET=... SERVICE_TOKEN=... docker compose up -d
```

Stop and delete data: `docker compose down -v`.

## Local development

```bash
docker compose up -d db          # PostgreSQL on localhost:5432

# then, one terminal per service (defaults shown; see docs/architecture.md):
go run ./audit-service           # :50056
go run ./team-service            # :50054
go run ./conflict-service        # :50055
go run ./auth-service            # :50051
go run ./file-service            # :50052
go run ./version-service         # :50053
FRONTEND_DIR=./frontend GATEWAY_ADDR=:8090 go run ./gateway   # http://localhost:8090
```

Every service runs database migrations automatically at startup.

## Tests

```bash
make test               # unit tests
make test-integration   # full E2E: PostgreSQL in Docker, all services,
                        # the real HTTP API (requires Docker)
make vet && make fmt
```

The integration suite (`test/integration/`) boots the whole stack —
Postgres container, seven binaries — and walks through registration, uploads,
permission grants, a concurrent-edit 409 conflict and its resolution,
history/diff/revert, team inheritance, revocation and per-actor audit trails.

## Repository layout

```
proto/            protobuf contracts (source of truth)
gen/              generated Go gRPC code (checked in)
pkg/              shared libraries: db+migrations, auth, middleware, storage,
                  diff, permissions, audit client, actor, config, grpcutil
auth-service/     file-service/   version-service/
team-service/     conflict-service/   audit-service/
gateway/          REST API + static frontend server
frontend/         index.html, styles.css, app.js
test/integration/ end-to-end suite (build tag: integration)
docs/             architecture, API reference, Git Flow
```

## Documentation

- [docs/architecture.md](docs/architecture.md) — services, data model, auth,
  conflict-resolution flow
- [docs/api.md](docs/api.md) — REST API reference
- [docs/git-flow.md](docs/git-flow.md) — branching and release process
