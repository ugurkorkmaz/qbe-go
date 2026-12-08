## Summary

<!-- What problem does this change solve, and how? -->

## Testing

<!-- Which commands or suites did you run? -->

- [ ] `gofmt -w .`
- [ ] `go vet ./...`
- [ ] `go test -count=1 ./...`
- [ ] `QBE_RUNTIME=1 go test -count=1 ./test/... -timeout 400s` (for backend/ABI changes)
- [ ] `go run ./cmd/qbe-dev bench budget -qbe /path/to/qbe` (for code-generation changes)

## Checklist

- [ ] Tests cover the behavior change.
- [ ] User-visible changes are added under `[Unreleased]` in `CHANGELOG.md`.
- [ ] Documentation under `docs/` is updated when public behavior or API changes.
- [ ] The five required CI checks are expected to stay green.
- [ ] This change does not add CGO or third-party Go modules.

## Compatibility

<!-- Target, ABI, API, or performance impact. Write "none" if not applicable. -->
