# Stability and Versioning

QBE-Go is pre-1.0. The compiler is usable and well tested, but the public Go API
is still allowed to evolve. This document explains what "public" means, how
versions are managed, and what must be true before v1.0.

## Versioning

QBE-Go follows semantic versioning with the usual pre-1.0 caveat:

- **Patch releases** (`v0.15.0` → `v0.15.1`) contain fixes and documentation
  updates. They do not intentionally break the public API or supported target
  behavior.
- **Minor releases** (`v0.15.x` → `v0.16.0`) may include new features,
  optimizations, target changes, or public API adjustments. Any known breaking
  change is called out in [`CHANGELOG.md`](../CHANGELOG.md).
- **Major release** (`v1.0.0`) freezes the public API described below.

Because QBE-Go is pre-1.0, a patch release is the only line that promises
source compatibility. Pin an exact release if you embed the library.

## Public API

The following packages are intended for library users:

| Package | Purpose | Stability |
|---|---|---|
| `ir` | Core IR types, functions, blocks, instructions, data, debug locations | Public |
| `parser` | QBE `.ssa` parser | Public |
| `builder` | Fluent IR construction | Public |
| `analysis` | CFG, dominators, liveness, SSA construction, verification | Public |
| `opt` | Optimization passes | Public, low-level |
| `codegen` | Spilling and register allocation | Public, low-level |
| `arch` | Target interface and register configuration | Public |
| `arch/arm64` | Apple/Linux ARM64 target | Public |
| `arch/amd64` | Linux/System V AMD64 target | Public |
| `pipeline` | Shared parse/optimize/lower/emit orchestration | Public |
| `util` | Small shared helpers such as `BitSet` | Public, low-level |

The following are not public API:

- `internal/`: private implementation details.
- `cmd/qbe-go` and `cmd/qbe-dev`: command-line programs; their flags and output
  are documented in the README and command help, but their Go packages are not
  importable APIs.
- `test/bench/`: benchmarks, not a supported library surface.
- `test/`, `test/*`: test harnesses, generated test corpora, and test-only
  frontends. They may change without notice.
- Generated assembly text is not a stable API. The compiler aims for correct,
  compact output, but instruction selection and layout may change between
  releases.

Low-level packages (`opt`, `codegen`, `analysis`, `util`) are public so the
pipeline can be embedded and extended. Their individual functions may change
more often than the high-level `pipeline.CompileSSA` entry point.

### Recommended entry points

- **Standalone compiler:** `cmd/qbe-go` (CLI) or `pipeline.CompileSSA` (text
  input).
- **Frontend integration:** build `ir.Function` values with `builder` or your
  own frontend, run `analysis.SSA`, then `pipeline.CompileFunction`.
- **Custom passes:** import `analysis` and `opt`, and preserve the pipeline
  ordering documented in [`architecture.md`](architecture.md).
- **Custom targets:** implement `arch.Target`; use `arch/arm64` or
  `arch/amd64` as a reference.

All exported declarations in these packages carry Go doc comments. Target
internals and test-only helpers are deliberately unexported. The
`internal/apidoc` test runs with the normal suite and fails when a supported
public package gains an undocumented export.

## Deprecation policy

Before v1.0:

- Deprecated APIs are marked with a `Deprecated:` comment and, where practical,
  kept for at least one minor release.
- Breaking changes are documented in `CHANGELOG.md` and, for significant
  changes, in the PR description.

At v1.0 and later:

- A deprecated public API remains available for at least one minor release
  before removal.
- Removals happen only in a major release.
- Security fixes may require a patch release outside the normal schedule.

## Target support

The supported target matrix is documented in
[`targets-and-abi.md`](targets-and-abi.md):

| Target | CLI name | Status |
|---|---|---|
| macOS ARM64 | `arm64_apple` | **Primary** |
| Linux ARM64 | `arm64` | **Supported** |
| Linux AMD64 | `amd64`, `amd64_sysv` | **Supported** |

Dropping a supported target is a major-version change after v1.0. Before v1.0,
target changes are called out in the changelog. Features such as
general-dynamic TLS, Windows, RISC-V, and 32-bit targets are explicitly outside
the current support matrix.

## Release process

1. Changes land through a pull request with all five required CI checks green.
2. `CHANGELOG.md` is updated under `[Unreleased]`.
3. A release PR moves the unreleased entries into a versioned section and
   updates version references in the README and documentation.
4. The maintainer tags the merge commit with `v*`.
5. The release workflow builds `darwin/arm64`, `linux/arm64`, and `linux/amd64`
   archives, generates `SHA256SUMS`, and publishes the GitHub release.
6. The downloaded archives and checksums are verified, and each binary is run
   with `-version`.

Detailed testing and CI information is in [`testing.md`](testing.md).

## v1.0 criteria

Before calling the API stable, the project should have:

- every public package documented at the package level and through `go doc`;
- a reviewed public API with no accidental exports;
- a semver and deprecation policy in place (this document);
- several consecutive releases with the full corpus, cproc, Hare, and runtime
  suites green;
- the five-check CI matrix and performance budgets stable across releases;
- documented embedding, ABI, target, and release processes;
- no known correctness or security issue that blocks production use;
- release archives verified on all three supported targets.

The v1.0 release is a compatibility commitment, not a claim that every QBE
feature is implemented. The supported subset will remain explicitly documented.

## Reporting problems

- Bugs and feature requests: use the issue templates.
- Security issues: follow [`SECURITY.md`](../SECURITY.md).
- Contribution process: see [`CONTRIBUTING.md`](../CONTRIBUTING.md).
