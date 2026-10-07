# Git Flow

The repository follows **Git Flow**: a permanent production branch, a
permanent integration branch and short-lived feature branches.

```
main ──●──────────────●─────────────●  (releases, always deployable)
        \            / \           /
         \          /   \         /
develop ──●──●──●──●──●──●──●──●──●──  (integration)
           \ /  \ /  \ /  \ /  \ /
          feature/* branches (one per unit of work)
```

## Branches

| Branch | Lifetime | Role |
|---|---|---|
| `main` | permanent | released, deployable state; only release merges |
| `develop` | permanent | latest integrated changes awaiting release |
| `feature/<name>` | short-lived | one feature/fix, branched from `develop` |

## Rules used in this project

1. Everything lands on `develop` **through a feature branch**, never directly.
2. Feature branches are merged with `--no-ff` so the branch and its intent
   stay visible in history:

   ```bash
   git checkout develop
   git checkout -b feature/gateway
   # ... commits ...
   git checkout develop
   git merge --no-ff feature/gateway -m "Merge branch 'feature/gateway' into develop"
   git branch -d feature/gateway
   ```

3. A feature branch is only merged when it is **complete and verified**:
   `go build ./...`, `go vet ./...`, `go test ./...` pass (plus
   `go test -tags integration` for end-to-end work).
4. Commits are conventional and scoped to the component:
   `feat(file): ...`, `feat(gateway): ...`, `test: ...`, `fix(auth): ...`,
   `docs(api): ...`, `chore(docker): ...`
5. Releases merge `develop` → `main` the same way and are tagged.

## History of this build

| Branch | Content |
|---|---|
| `feature/proto-and-shared` | protobuf contracts, generated code, shared `pkg/` |
| `feature/auth-service` | authentication service + tests |
| `feature/file-service` | uploads, storage, optimistic commits |
| `feature/version-service` | history, diff, revert |
| `feature/team-service` | teams, members, permissions, access checks |
| `feature/conflict-service` | detection, three-way merge, resolution |
| `feature/audit-service` | append-only audit trail |
| `feature/gateway` | REST API, JWT termination, static serving |
| `feature/frontend` | HTML/CSS/JS client |
| `feature/testing` | Docker-based end-to-end suite |
| `feature/docker` | Dockerfile + docker-compose stack |
| `feature/docs` | README and `docs/` |

## Day-to-day workflow

```bash
git checkout develop
git pull
git checkout -b feature/my-change
# work, commit in small conventional units
make test && make vet          # (integration: make test-integration)
git checkout develop
git merge --no-ff feature/my-change -m "Merge branch 'feature/my-change' into develop"
```
