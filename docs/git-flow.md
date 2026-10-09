# Git Flow

The repository follows **Git Flow**: a permanent production branch, a
permanent integration branch and short-lived feature, release and hotfix
branches.

```
main ──●──────────────●─────────────●──────────●  (releases + hotfixes)
        \            / \           /            \
         \          /   \         /              \
develop ──●──●──●──●──●──●──●──●──●──●──●──●──●──●  (integration)
           \ /  \ /  \ /  \ /  \ /  \ /   \ /
          feature/* branches        hotfix/* (branch from main, merge back
                                               into main AND develop)
```

## Branches

| Branch | Lifetime | Role |
|---|---|---|
| `main` | permanent | released, deployable state; only release and hotfix merges |
| `develop` | permanent | latest integrated changes awaiting release |
| `feature/<name>` | short-lived | one feature/fix, branched from `develop` |
| `release/<version>` | short-lived | stabilisation before a release, branched from `develop` |
| `hotfix/<name>` | short-lived | urgent production fix, branched from `main` |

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
5. Integration happens through a **pull request**: every `feature/*`, `release/*`
   and `hotfix/*` branch is opened as a PR into `develop` (hotfixes also into
   `main`) and reviewed before it is merged with `--no-ff`. The PR template
   (`.github/pull_request_template.md`) lists the checks a reviewer expects.
6. Releases cut a `release/<version>` branch from `develop`, get stabilised,
   then merge into `main` (tagged) **and back into `develop`**.
7. A hotfix is the only branch cut from `main` — see below.

## Releases

```bash
git checkout develop
git checkout -b release/1.1.0
# fix only; no new features. Bump the version, update the changelog.
make test && make vet && make test-integration
git checkout main
git merge --no-ff release/1.1.0 -m "release: v1.1.0"
git tag -a v1.1.0 -m "TeamVault v1.1.0"
git checkout develop
git merge --no-ff release/1.1.0 -m "Merge release/1.1.0 back into develop"
git branch -d release/1.1.0
git push origin main develop --tags
```

## Hotfixes

A hotfix is for **urgent production problems only**. It is branched from
`main` (never `develop`), fixed with the smallest possible change, then merged
into `main` *and* `develop` so the fix is not lost at the next release.

```bash
git checkout main
git pull
git checkout -b hotfix/session-expiry      # never from develop
# minimal fix + regression test
make test && make vet                      # integration if the fix touches it
git commit -am "fix(auth): reject expired session tokens"

# 1) back to production
git checkout main
git merge --no-ff hotfix/session-expiry -m "Merge branch 'hotfix/session-expiry' into main"
git tag -a v1.0.1 -m "TeamVault v1.0.1 (hotfix)"
git push origin main --tags

# 2) propagate to the integration branch
git checkout develop
git merge --no-ff hotfix/session-expiry -m "Merge branch 'hotfix/session-expiry' into develop"
git branch -d hotfix/session-expiry
git push origin develop
```

If `develop` already contains newer work, resolve any conflicts there — do not
rebase the hotfix onto `develop`, which would break the `main` history.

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
