# Testing

QBE-Go separates compilation checks from execution. The default `go test ./...`
path never runs generated binaries; runtime tests are opt-in and resource
limited.

## Default tests: compile and assemble only

```sh
go test -count=1 ./...
```

This:

- Runs the selected upstream-derived corpus through the same pipeline as the
  CLI. The ARM64 list contains **59 tests**; AMD64 adds `dark.ssa` and
  `_chacha20.ssa` for a **61-test** corpus.
- Writes each generated assembly file to a temporary directory.
- Assembles it with `cc -c` and a 20-second timeout.
- Does not execute the resulting object or binary.

This is the safe default for CI and local development. If no C compiler is
available, tests that need `cc` are skipped.

## Runtime tests: opt-in and limited

```sh
QBE_RUNTIME=1 go test -count=1 ./test/... -timeout 400s
```

This executes **57 generated binaries** from the shared corpus, plus extra
AMD64 cases where supported. Each program has a 3-second context timeout, a
shell-level CPU limit, a file-size limit, and output capped at 256 KiB. Expected
output and C driver code are extracted from the upstream `>>> output` and
`>>> driver` comment sections.

Use `QBE_TARGET` to force a target when the host default is not the one you
want to test:

```sh
QBE_RUNTIME=1 QBE_TARGET=arm64 go test -count=1 ./test/... -timeout 400s
```

## Corpus notes

- `dark.ssa` is excluded from ARM64 because upstream QBE skips it on
  `arm64_apple`; it runs on AMD64.
- `queen.ssa` is compile-only because its runtime exceeds the default budget.
- Files beginning with `_` are upstream developer/scratch tests and are not part
  of the harness, except for explicitly selected stress cases such as `_gcm2`
  and `_chacha20`.
- The aggregate and memory tests (`abi1`–`abi9`, `mem1`–`mem3`) validate
  interoperability with C drivers compiled by the platform C compiler.
- `_gcm2.ssa` is a non-SSA stress case with cyclic definitions; it is
  compile-only and must not hang the optimizer.

Run a single case:

```sh
go test ./test -run 'TestOriginalCompile/abi1.ssa' -v
QBE_RUNTIME=1 go test ./test -run 'TestOriginalRuntime/abi1.ssa' -v
```

## Generated test suites

The repository also contains generated tests under `test/`:

- `test/semantic` generates 36 deterministic programs with a known expected exit
  code. It covers arithmetic expressions, loops with phis, branches, memory
  loads/stores, allocation-backed loop counters, blits, branch phis, and pointer
  arguments passed to helper functions.
- `test/differential` compiles the same generated programs twice, once with the
  full optimizer and once with optimizations disabled, then compares results.
- `test/regalloc` generates high-register-pressure programs around and above the
  22-GPR limit, with and without call-live values.
- `test/abi` exercises ten-argument calls and mixed integer/floating/stack
  argument placement.

The default suite compiles and assembles these cases. Execution is opt-in:

```sh
QBE_RUNTIME=1 go test -count=1 ./test/semantic ./test/differential ./test/regalloc ./test/abi -v
```

## cproc integration

`test/cproc/` compiles C with [cproc], feeds the generated QBE IR through
QBE-Go, then assembles, links, and runs the result. It is an opt-in external
integration suite because cproc is a separate C compiler:

```sh
CPROC=/path/to/cproc/cproc CPROC_SOURCE=/path/to/cproc \
  go test -count=1 ./test/cproc -v
```

`cproc-qbe` must be next to the `cproc` binary. `CPROC_SOURCE` is optional and
adds cproc's golden `.qbe` outputs to the compile-only corpus. CI builds the
pinned cproc commit and runs the suite on Linux x86-64 and Linux ARM64. The
runtime suite covers arithmetic, control flow, structs, bitfields, floats,
varargs, function pointers, VLAs, TLS, global initializers, and libc string
calls.

[cproc]: https://github.com/michaelforney/cproc

## Hare integration

`test/harec/` uses the real Hare compiler frontend. `harec` emits QBE IL for
functions, loops, globals, and sub-word return types; QBE-Go compiles it, a C
driver links against it, and the result runs.

```sh
HAREC=/path/to/harec/.bin/harec go test -count=1 ./test/harec -v
```

The complete Hare test suite is also runnable against the QBE-Go CLI:

```sh
go build -o /tmp/qbe-go ./cmd/qbe-go
make -C /path/to/harec check QBE=/tmp/qbe-go
```

CI builds a pinned harec revision and runs both the focused integration test and
the full 39-test Hare suite on Linux AMD64 and Linux ARM64. Both architectures
pass all 39 tests.

## Test-only language frontends

`test/frontends/` contains small language frontends that emit QBE SSA and push
it through the same backend pipeline as the CLI. They are intentionally kept
under `test/` rather than exposed as production commands.

The Brainfuck frontend is the reference implementation. It covers loops, phis,
memory access, libc I/O, and nested control flow. It also includes a `bfc`
command for terminal use:

```sh
go build -o /tmp/bfc ./test/frontends/bf/cmd/bfc
/tmp/bfc -o hello.s hello.bf
cc hello.s -o hello
./hello
```

Use `bfc -S` to emit QBE SSA instead of assembly. See
[`../test/frontends/README.md`](../test/frontends/README.md) for the frontend
API and instructions for adding another language.

```sh
go test ./test/frontends/...
QBE_RUNTIME=1 go test ./test/frontends -run TestFrontendRuntime -v
```

## Fuzzing

The parser and the full SSA-to-assembly pipeline have fuzz targets. Normal
`go test ./...` runs their seed corpus; active fuzzing is opt-in:

```sh
go test ./parser -run '^$' -fuzz '^FuzzParse$' -fuzztime=30s
go test ./pipeline -run '^$' -fuzz '^FuzzCompileSSA$' -fuzztime=30s
```

The pipeline target covers parsing, SSA analyses, optimization, spilling, ABI
lowering, register allocation, and emission. Its seed corpus includes
allocation-backed loops, constant blits, pointer-call memory access, and both
parser and full-pipeline coverage of these shapes. Generated crash corpora are
kept under the package's `testdata/fuzz/` directory and become regression tests.
A separate nightly workflow runs five-minute fuzz sessions for both targets.

## Coverage

Coverage is collected in CI for the platform-independent test suite:

```sh
go test -count=1 -covermode=atomic -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
```

The CI workflow uploads `coverage.out` as an artifact.

## Continuous integration

The workflow in `.github/workflows/ci.yml` runs on pull requests and manual
dispatch, not on post-merge `main` pushes. Main uses a ruleset that requires a
pull request and all five checks before merge:

- **macOS arm64:** trusted same-repository PRs (`OWNER`, `MEMBER`, or
  `COLLABORATOR`) run on a self-hosted Apple-silicon runner; fork and bot PRs
  fall back to GitHub-hosted macOS. The job runs formatting, `go vet`, the full
  compile/assemble suite, a benchmark smoke run, the performance budget, and the
  opt-in runtime suites. The self-hosted runner still runs as the host user; use
  a dedicated user or VM if stronger isolation is required.
- **Linux build:** `go vet`, the platform-independent suite, AMD64 compile/
  assemble tests, cproc integration, and the full Hare suite, plus the opt-in
  upstream runtime corpus on x86-64 and the AMD64 size budget.
- **Linux arm64:** the upstream corpus plus semantic, differential, ABI,
  regalloc, frontend, cproc integration, the full Hare suite, and runtime suites
  on native ARM64 hardware.
- **Fuzz smoke:** short parser and pipeline fuzzing runs against both Mach-O and
  ELF emission.
- **Coverage:** generates and uploads the coverage profile.

No secrets are required. The cproc and harec jobs download pinned public source
archives and build them with the host C compiler. All GitHub Actions are pinned
to commit SHAs.

The same checks are available through the developer CLI:

```sh
go vet ./...
go run ./cmd/qbe-dev test
go run ./cmd/qbe-dev test -runtime
```

`qbe-dev test` runs the unit/compile suite; `-runtime` adds the opt-in
execution suite. The raw `go test` commands remain available for focused runs.

## Releases

Tagging a commit with `v*` triggers `.github/workflows/release.yml`. The workflow
builds versioned `darwin/arm64`, `linux/arm64`, and `linux/amd64` archives,
generates a combined `SHA256SUMS`, and publishes the assets to the GitHub
release. Release builds inject the tag into `qbe-go -version` with linker flags.
Archives include the binary, README, CHANGELOG, LICENSE, and the `docs/`
directory.

The current release is **v0.15.0**.

## Development workflow

Common commands:

```sh
# Format
gofmt -w .

# Static checks
go vet ./...

# Safe compile/assemble suite
go test -count=1 ./...

# Opt-in runtime suite
QBE_RUNTIME=1 go test -count=1 ./test -run TestOriginalRuntime -timeout 300s

# Benchmarks
go test ./bench -bench . -benchmem -count=3

# Performance budget against a local C QBE
go run ./cmd/qbe-dev bench budget -qbe /path/to/qbe
```

When adding or changing a feature:

1. Add a focused parser or IR test.
2. Add an optimization unit test if the change touches `opt/`.
3. Add a compile test and, for code that executes, a runtime driver section.
4. Run the full default suite and the opt-in runtime suite for backend/ABI
   changes.
5. Keep generated assembly comments and diagnostics useful; they are part of the
   debugging experience.

### Debugging generated code

- Use `-o out.s` and inspect block labels/comments in the emitted assembly.
- Compare the same `.ssa` input at different pipeline stages with `-dump-ir`.
- For ABI issues, build the generated `.s` with a C driver using `cc -g`.
- For register-pressure bugs, start with `test/spill1.ssa`; it exercises a
  deliberately high-pressure loop.
