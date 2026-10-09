## Summary

<!-- What does this change and why? Link the issue/feature. -->

## Branch type

- [ ] `feature/*` → `develop`
- [ ] `release/*` → `main` and `develop`
- [ ] `hotfix/*` → `main` and `develop` (branched from `main`)

## Checklist

- [ ] `go build ./...` passes
- [ ] `go vet ./...` passes
- [ ] `go test ./...` passes
- [ ] `go test -tags integration ./test/integration/...` passes (for end-to-end changes)
- [ ] Commits follow the conventional, component-scoped style (`feat(gateway): ...`)
- [ ] No secrets or credentials committed
- [ ] Docs updated (README / `docs/`) when behaviour or configuration changes

## Notes for reviewers

<!-- Anything non-obvious: migrations, new env vars, breaking changes. -->
