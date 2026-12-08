# Compatibility

QBE-Go implements the subset of QBE exercised by the upstream-derived corpus,
cproc, and Hare. This document lists the supported language surface, known
exclusions, and how the implementation compares with C QBE 1.3.

## Supported QBE subset

| Area | Support |
|---|---|
| **Top level** | `function`, `export function`, `data`, `export data`, `thread data`, `common data`, type definitions, `section` directives. |
| **Functions** | Scalar returns (`w`, `l`, `s`, `d`), void functions, aggregate returns via a hidden pointer, and variadic definitions. |
| **Control flow** | Basic blocks, fallthrough parsing, unconditional and conditional jumps, explicit `phi` nodes. |
| **Values** | Temporaries, integer and floating constants, symbols, `undef`, frame-relative values. |
| **Arithmetic** | `add`, `sub`, `mul`, `div`, `udiv`, `rem`, `urem`, `neg`; integer bitwise and shifts. |
| **Comparisons** | Word/long signed and unsigned comparisons; float/double comparisons including unordered forms. |
| **Memory** | `load`, `store`, byte/half/word/long/float/double widths, signed/unsigned narrow loads, `blit`. |
| **Conversions** | Integer extensions, `exts`, `truncd`, integer/float conversions, `cast`. |
| **Allocation** | `alloc4`, `alloc8`, `alloc16`, including dynamic-size stack allocation. |
| **Calls** | Scalar and typed calls, more than eight arguments, stack arguments, aggregate arguments/results. |
| **Aggregates** | Nested types, arrays, alignment, data fields, small GPR/FPR passing, HFAs, large values by reference, `sret`. |
| **Variadics** | Variadic calls and definitions; `vastart`/`vaarg` using Apple's stack-based `va_list` and the standard AAPCS64 register/stack `va_list`; System V AMD64 varargs. |
| **Environment** | QBE `env` parameters and call arguments through `x9` on ARM64. |
| **TLS** | `thread data`, `thread $sym`, Mach-O TLS descriptors, and ELF initial-exec TLS. |
| **Debug info** | `dbgfile`/`dbgloc` metadata; `-g` emits `.file`/`.loc` on ARM64 and AMD64. |
| **Linkage** | `export`, `section` flags, and `common data` with QBE zero-initialization and alignment rules. |

The included tests are the authoritative compatibility check. Features outside
the table may parse but are not necessarily lowered correctly.

## Known exclusions

- `test/dark.ssa` is excluded from ARM64 because upstream QBE itself skips it
  on `arm64_apple`; it runs on AMD64.
- `test/queen.ssa` is compile-only because its runtime exceeds the default safety
  budget.
- Files beginning with `_` are upstream developer/scratch tests and are not part
  of the harness, except for explicitly selected stress cases.
- Linux ARM64 is validated against the curated corpus and PIE/shared-library
  smoke tests. macOS remains the primary, most battle-tested target.
- AMD64 is Linux/System V only. Windows, general-dynamic TLS, and broader
  shared-library toolchain combinations are not covered.
- RISC-V and 32-bit targets are not implemented.

## Comparison with C QBE

| Feature | Original QBE (C) | QBE-Go |
|---|---|---|
| Implementation language | C99 | Go |
| Input | `.ssa` text | `.ssa` text + Builder API |
| Output targets | AMD64, ARM64, RISC-V | ARM64 Apple/Linux; Linux AMD64 (System V) |
| Dependencies | libc | Go standard library |
| Aggregate ABI | Full | AAPCS64 aggregates/HFAs; SysV AMD64 register and memory aggregates, `sret` |
| Variadic functions | Full | ARM64 and SysV AMD64 calls/definitions (`vastart`/`vaarg`) |
| TLS / `env` | Available | ARM64 Mach-O/ELF TLS; AMD64 initial-exec TLS; QBE `env` |
| Runtime test harness | Upstream suite | Curated, opt-in, resource-limited harness |
| Primary goal | Production compiler backend | Readable, hackable Go backend |

QBE-Go is not a drop-in replacement for every QBE feature. It is a focused,
independently implemented backend that follows QBE's IR design and validates
itself against a substantial portion of the upstream test corpus. For the
supported targets it also implements QBE 1.3 section/common linkage,
`dbgfile`/`dbgloc` debug directives, and sub-word ABI classes.

On the representative `arm64_apple` workloads, object `__TEXT` sizes match or
beat C QBE on all 12 samples: `mandel` is 332 B vs 352 B, `collatz` 188 B vs
236 B, `spill1` 256 B vs 296 B, `tls` 648 B vs 728 B, `load2` 80 B vs 188 B,
and `vararg2` 2,236 B vs 2,596 B.

## Current limitations

- **Linux ARM64 is newly validated.** macOS remains the primary, most
  battle-tested target. Linux coverage focuses on the curated QBE corpus and
  PIE/shared-library smoke tests; distro/toolchain combinations are narrower.
- **AMD64 platform scope.** It is Linux/System V only. Initial-exec TLS is
  supported for executables and startup-loaded shared libraries; general-
  dynamic TLS/`dlopen`, the Windows ABI, and broader PIE/shared-library
  toolchain combinations are not covered.
- **Conservative alias roots.** GVN is offset- and width-sensitive within a
  root, but does not yet have full points-to analysis. Store forwarding and DSE
  are block-local.
- **SCCP is conservative.** It folds constants, copies, and constant branches;
  more aggressive conditional propagation remains future work.
- **Not all of QBE is implemented.** The supported subset is defined by the
  parser, backend, and test corpus; unsupported features may fail to parse or
  lower.
- **Runtime tests are opt-in.** This is a safety decision: generated code is not
  executed during ordinary `go test ./...`.
- **Pre-1.0 API.** Public package APIs may change before v1.0.

## Possible next steps

- Broader ARM64 coverage: more libc/toolchain combinations, cross-distro CI,
  and additional shared-library edge cases.
- Full points-to analysis and cross-block store forwarding/dead-store
  elimination.
- More aggressive conditional constant propagation and loop optimizations.
- Further register-allocation and copy-coalescing tuning.
- AMD64: general-dynamic TLS/`dlopen`, Windows ABI, and broader PIE/shared-
  library toolchain coverage.
- More upstream QBE tests and cross-target CI.
- Performance budgets in CI for compile work, code size, and runtime.

## FAQ

### Is QBE-Go production-ready?

It is pre-1.0 but tested far beyond a toy. The supported targets pass the
upstream-derived corpus, real cproc and Hare programs, and runtime parity
checks. Use a pinned release for production work and expect API changes before
v1.0.

### Does it require CGO or a C compiler?

No CGO. The compiler and library are pure Go. A C compiler is only needed to
assemble and link generated assembly, and to run the integration tests.

### Can I use it on Linux or Windows?

Yes for Linux ARM64 (`-t arm64`) and Linux x86-64 (`-t amd64`). Both targets
support PIE executables and startup-loaded shared libraries. General-dynamic
TLS/`dlopen` and Windows are not implemented.

### Can I use QBE-Go as a library?

Yes. The parser, IR, analyses, optimizations, code generator, and targets are
separate packages. See [`library.md`](library.md) for a complete pipeline
example.

### Why doesn't GVN merge loads across blocks?

GVN carries load facts across control-flow joins only when the same canonical
result is available from every predecessor. A store on any path invalidates the
corresponding root, and calls or unknown stores invalidate all remembered loads.
This is a conservative must-available analysis rather than a field-sensitive
points-to analysis.

### How do I add a new backend?

Implement the `arch.Target` interface and wire it into `cmd/qbe-go/main.go`. The
interface covers register configuration (`Registers`), register naming, ABI
lowering, function emission, and data emission. `arch/amd64` is a Linux System V
backend and a useful reference.

### Why are runtime tests opt-in?

They execute generated binaries. The default test path is intentionally safe for
CI and untrusted changes. The opt-in harness adds timeouts, CPU/file limits, and
capped output.
