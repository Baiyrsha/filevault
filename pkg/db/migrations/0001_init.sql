-- TeamVault initial schema

CREATE TABLE users (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    username      TEXT NOT NULL UNIQUE,
    email         TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE teams (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    created_by  UUID NOT NULL REFERENCES users(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE team_members (
    team_id   UUID NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
    user_id   UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role      TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'member')),
    joined_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (team_id, user_id)
);

CREATE TABLE files (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name            TEXT NOT NULL,
    owner_id        UUID NOT NULL REFERENCES users(id),
    team_id         UUID REFERENCES teams(id) ON DELETE SET NULL,
    current_version INT NOT NULL DEFAULT 1,
    content_hash    TEXT NOT NULL,
    size_bytes      BIGINT NOT NULL,
    mime_type       TEXT NOT NULL DEFAULT 'application/octet-stream',
    is_deleted      BOOLEAN NOT NULL DEFAULT FALSE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE file_versions (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    file_id      UUID NOT NULL REFERENCES files(id) ON DELETE CASCADE,
    version      INT NOT NULL,
    content_hash TEXT NOT NULL,
    size_bytes   BIGINT NOT NULL,
    created_by   UUID NOT NULL REFERENCES users(id),
    comment      TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (file_id, version)
);

CREATE TABLE permissions (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    file_id    UUID NOT NULL REFERENCES files(id) ON DELETE CASCADE,
    user_id    UUID REFERENCES users(id) ON DELETE CASCADE,
    team_id    UUID REFERENCES teams(id) ON DELETE CASCADE,
    role       TEXT NOT NULL CHECK (role IN ('read', 'edit', 'admin')),
    granted_by UUID REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (user_id IS NOT NULL OR team_id IS NOT NULL),
    UNIQUE (file_id, user_id),
    UNIQUE (file_id, team_id)
);

CREATE TABLE conflicts (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    file_id         UUID NOT NULL REFERENCES files(id) ON DELETE CASCADE,
    base_version    INT NOT NULL,
    current_version INT NOT NULL,
    incoming_hash   TEXT NOT NULL,
    incoming_size   BIGINT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved')),
    detected_by     UUID REFERENCES users(id),
    detected_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    resolved_by     UUID REFERENCES users(id),
    resolved_at     TIMESTAMPTZ,
    resolution      TEXT CHECK (resolution IN ('auto_merged', 'manual_merge', 'overwrite', 'keep_current'))
);

CREATE TABLE audit_logs (
    id            BIGSERIAL PRIMARY KEY,
    actor_id      TEXT NOT NULL DEFAULT '',
    actor_name    TEXT NOT NULL DEFAULT '',
    action        TEXT NOT NULL,
    resource_type TEXT NOT NULL DEFAULT '',
    resource_id   TEXT NOT NULL DEFAULT '',
    detail        TEXT NOT NULL DEFAULT '{}',
    at            TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- audit_logs is append-only: reject UPDATE and DELETE at the database level.
CREATE OR REPLACE FUNCTION forbid_audit_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'audit_logs is append-only';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER audit_logs_immutable
    BEFORE UPDATE OR DELETE ON audit_logs
    FOR EACH ROW EXECUTE FUNCTION forbid_audit_mutation();

CREATE INDEX idx_files_owner ON files (owner_id);
CREATE INDEX idx_files_team ON files (team_id);
CREATE INDEX idx_files_updated ON files (updated_at DESC);
CREATE INDEX idx_file_versions_file ON file_versions (file_id, version DESC);
CREATE INDEX idx_team_members_user ON team_members (user_id);
CREATE INDEX idx_permissions_file ON permissions (file_id);
CREATE INDEX idx_permissions_user ON permissions (user_id);
CREATE INDEX idx_permissions_team ON permissions (team_id);
CREATE INDEX idx_conflicts_file ON conflicts (file_id, status);
CREATE INDEX idx_conflicts_status ON conflicts (status);
CREATE INDEX idx_audit_actor ON audit_logs (actor_id, at DESC);
CREATE INDEX idx_audit_action ON audit_logs (action, at DESC);
CREATE INDEX idx_audit_resource ON audit_logs (resource_type, resource_id);
CREATE INDEX idx_audit_at ON audit_logs (at DESC);
