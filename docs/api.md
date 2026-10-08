# REST API reference

Base URL: `http://localhost:8090` (gateway; override with `GATEWAY_PORT`). All endpoints return JSON
(`Content-Type: application/json; charset=utf-8`) unless noted.

**Authentication** — send `Authorization: Bearer <token>` on every endpoint
except `register`/`login`. Missing/invalid tokens → `401 {"error": "..."}`.

**Errors** — non-2xx responses are `{"error": "<message>"}`. Mapping:
`400` invalid input · `401` unauthenticated · `403` forbidden ·
`404` not found · `409` conflict (also optimistic-lock failures) ·
`413` upload too large (64 MiB max) · `500` internal.

---

## Auth

### POST /api/auth/register — `201`
```json
{ "username": "alice", "email": "alice@example.com", "password": "min 8 chars" }
→ { "user": { "id", "username", "email", "createdAt" } }
```
Username: 3–32 chars of letters, digits, `_`, `.`, `-`. Password: ≥ 8 chars.
Duplicate username/email → `409`.

### POST /api/auth/login — `200`
```json
{ "username": "alice", "password": "..." }
→ { "token": "<jwt>", "user": { ... } }
```

### GET /api/me — `200`
`→ { "user": { ... } }` (falls back to `{ "id", "username" }` if lookup fails)

---

## Files

### GET /api/files — `200`
Lists files visible to the caller (owner, team membership, or grants).
`→ { "files": [ fileDTO ] }`

### POST /api/files — `201` (multipart/form-data)
| field | required | notes |
|---|---|---|
| `file` | yes | raw bytes, max 64 MiB |
| `name` | no | defaults to the upload filename |
| `team_id` | no | share with a team (caller must be a member) |
| `comment` | no | stored as the v1 comment |

`→ { "file": fileDTO }`

**fileDTO** = `{ id, name, ownerId, ownerName, teamId, currentVersion,
contentHash, sizeBytes, mimeType, createdAt, updatedAt }` (unix seconds)

### GET /api/files/{id} — `200`
`→ { "file": fileDTO }` — requires `read`.

### DELETE /api/files/{id} — `200`
Soft delete; requires `admin`. `→ { "deleted": true }`

### GET /api/files/{id}/download — `200`
Current content as an attachment (`Content-Disposition`).
Query `?version=N` selects a historical version.

### GET /api/files/{id}/versions/{n}/download — `200`
Version `n` as an attachment.

### POST /api/files/{id}/edit — `200 | 409` (multipart/form-data)
| field | required | notes |
|---|---|---|
| `file` | yes | new content |
| `base_version` | yes | the version you edited from (integer ≥ 0) |
| `comment` | no | |

- `200 → { "file": fileDTO }` (now `currentVersion = base + 1`)
- `409 → { "conflict": true, "conflictId", "currentVersion", "message" }`
  when `base_version` is stale — resolve via the conflict endpoints.
- Identical content to HEAD → no new version, `200`.

### GET /api/files/{id}/versions — `200`
`→ { "versions": [ { number, contentHash, sizeBytes, createdBy,
createdByName, comment, createdAt } ] }`

### GET /api/files/{id}/diff?from=1&to=2 — `200`
Line diff between two versions.
`→ { "lines": [ { op: "SAME|ADD|DEL", fromLine, toLine, text } ],
     "additions", "deletions" }`

### POST /api/files/{id}/revert — `200`
```json
{ "version": 1, "comment": "optional" }
→ { "version": { ...versionDTO } }   // the newly created version
```
Non-destructive: commits the old content as a new version.

---

## Permissions

### GET /api/files/{id}/permissions — `200`
`→ { "permissions": [ { id, fileId, fileName, userId, username, teamId,
teamName, role, grantedBy, createdAt } ] }`

### POST /api/files/{id}/permissions — `201`
```json
{ "username": "bob", "role": "read|edit|admin" }   // or { "teamId": "..." }
→ { "permission": { ... } }
```

### DELETE /api/permissions/{id} — `200`
`→ { "revoked": true }`

---

## Conflicts

### GET /api/files/{id}/conflicts — `200`
Open conflicts only (add `?all=true` for every conflict).
`→ { "conflicts": [ conflictDTO ] }`

**conflictDTO** = `{ id, fileId, fileName, baseVersion, currentVersion,
incomingHash, incomingSize, status, detectedBy, detectedAt, resolvedBy,
resolvedAt, resolution }`

### GET /api/conflicts/{id} — `200`
`→ { "conflict": conflictDTO }`

### GET /api/conflicts/{id}/preview — `200`
Dry-run three-way merge (nothing is committed).
```json
{ "conflict": {...}, "autoMerged": true|false,
  "mergedContent": "...", "fileId" }
```
`autoMerged: false` means overlapping regions are present and
`mergedContent` contains conflict markers.

### POST /api/conflicts/{id}/resolve — `200`
```json
{ "strategy": "auto_merge|manual|overwrite|keep_current", "content": "..." }
```
| strategy | effect |
|---|---|
| `auto_merge` | commit the clean three-way merge (fails if markers remain) |
| `manual` | commit `content` exactly as supplied |
| `overwrite` | commit the incoming (your) bytes |
| `keep_current` | discard your edit, keep HEAD (no new version) |

```json
→ { "conflict": {...}, "autoMerged", "mergedContent", "newVersion", "fileId" }
```

---

## Teams

### GET /api/teams — `200`
Teams the caller belongs to.
`→ { "teams": [ { id, name, description, createdBy, createdByName, createdAt, role } ] }`

### POST /api/teams — `201`
`{ "name", "description" }` → creator becomes `owner`.
`→ { "team": {...} }`

### GET /api/teams/{id} — `200`
`→ { "team": {...} }` (caller must be a member)

### GET /api/teams/{id}/members — `200`
`→ { "members": [ { userId, username, role, joinedAt } ] }`

### POST /api/teams/{id}/members — `201` (owner/admin)
`{ "username", "role": "member|admin|owner" }` → `201 { "member" }`.
Adding an existing member → `409`.

### PUT /api/teams/{id}/members/{userId} — `200`
`{ "role": "..." }` → `200 { "member" }`. The last owner cannot be demoted.

### DELETE /api/teams/{id}/members/{userId} — `200`
`→ { "removed": true }` (last owner cannot be removed)

---

## Audit

### GET /api/audit?limit=200&action=&resource_id=&actor_id= — `200`
Non-service callers are **always** restricted to their own trail.
```json
{ "entries": [ { id, actorId, actorName, action, resourceType,
                 resourceId, detail, at } ] }
```

---

## Static frontend

`GET /` serves `frontend/index.html`; other non-`/api/` paths serve files
from `FRONTEND_DIR` with path-traversal protection, falling back to
`index.html` for unknown routes.
