# Contributing to QBE-Go

Thanks for helping improve QBE-Go. This project is a pure-Go QBE backend:
correctness, a small dependency surface, and predictable code generation matter
more than adding features quickly.

## Before you start

- Read [`README.md`](README.md) for the project overview.
- Read [`docs/architecture.md`](docs/architecture.md) if you are changing the
  pipeline or a backend.
- Read [`docs/testing.md`](docs/testing.md) for the test harness and integration
  suites.
- For a substantial change, open an issue first so the design can be discussed.

## Development setup

Requirements:

- Go 1.25.5 or newer
- A C compiler (`cc`) for assembling and linking generated assembly
- macOS ARM64, Linux ARM64, or Linux x86-64

Build and test:

```sh
go build ./...
go test -count=1 ./...
go vet ./...
```

Run the opt-in runtime suite for backend, ABI, or register-allocation changes:

```sh
QBE_RUNTIME=1 go test -count=1 ./test/... -timeout 400s
```

Run benchmarks and the performance budget if your change affects code
generation:

```sh
go test ./test/bench -bench . -benchmem -count=3
go run ./cmd/qbe-dev bench budget -qbe /path/to/qbe
```

`cc` is only needed to assemble generated assembly and to run integration
tests. The compiler itself must remain pure Go: no CGO and no third-party Go
modules.

## What to test

- **Parser or IR changes:** add a focused parser/IR test.
- **Optimization changes:** add a pass-level test and, when behavior can be
  observed, a compile/runtime case.
- **ABI or register-allocation changes:** run the full default suite and the
  opt-in runtime suite on at least one ARM64 target. Linux AMD64 changes should
  also run the AMD64 runtime corpus.
- **Frontend or CLI changes:** add a CLI-level test and update the relevant
  documentation.
- **Performance changes:** include before/after numbers from
  `qbe-dev bench time` and keep the CI performance budget green.

Do not execute generated binaries in the default test path. Runtime tests are
opt-in because they execute compiler output; use the existing harness timeouts
and resource limits.

## Pull requests

Pull requests are the validation gate. `main` requires a pull request and all
five CI checks; there is no post-merge CI on `main`.

A good PR:

- explains the problem and the chosen approach;
- keeps unrelated formatting or refactoring out of the change;
- includes tests for behavior changes;
- updates `CHANGELOG.md` under `[Unreleased]` for user-visible changes;
- updates the relevant document under `docs/` when behavior or public API
  changes;
- passes `gofmt`, `go vet`, the default test suite, and the performance budget
  when code generation is affected.

Use clear commit messages. Squashing fixup commits before review is welcome.

## Code style

- Run `gofmt -w .`.
- Keep packages small and explicit; prefer standard-library types.
- Do not add dependencies without a strong reason.
- Preserve the pipeline contract documented in
  [`docs/architecture.md`](docs/architecture.md). In particular, `CopyProp` runs
  before `PhiElim`, spilling runs before ABI lowering, and ABI lowering runs
  before register allocation.
- Unsupported opcodes and target features must return a clear error rather than
  emitting questionable assembly.
- Keep generated assembly comments and diagnostics useful. They are part of the
  debugging experience.

## Adding a target

Implement the `arch.Target` interface and wire it into `cmd/qbe-go/main.go`.
`arch/amd64` is the reference for a second backend. Add compile/assemble tests,
runtime tests where possible, target documentation, and CI coverage before
calling the target supported.

## Reporting bugs and security issues

- Use the bug report template for reproducible compiler or CLI issues. Include
  the commit, host, target, input, expected output, and actual output.
- Do not report security issues in a public issue. Follow
  [`SECURITY.md`](SECURITY.md).

## License

By contributing, you agree that your contributions are licensed under the
Apache License 2.0. See [`LICENSE`](LICENSE).
