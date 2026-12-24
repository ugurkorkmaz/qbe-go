# Changelog

All notable changes to this project will be documented in this file.

## [v0.18.0] - 2026-12-24

This minor release adds a loop-invariant code motion pass to the optimizer, hoisting pure loop-invariant scalar instructions into a loop preheader.

### Added

- Added a LICM (loop-invariant code motion) optimization pass that hoists pure, non-trapping, loop-invariant scalar instructions to a valid loop preheader.

## [v0.17.0] - 2026-12-13

This minor release adds a set of self-contained QBE example programs and makes
the browser playground's example menu build directly from `examples/*.ssa`.

### Added

- Example QBE programs covering recursion, loops, aggregates, variadic calls,
  memory access, and a Brainfuck-to-QBE compiler written in QBE SSA.

### Changed

- The browser playground now generates its example menu from `examples/*.ssa`
  instead of hardcoding samples, so new examples appear automatically after a
  rebuild.
- GitHub Pages redeploys when `examples/**` changes.

## [v0.16.0] - 2026-12-09

This minor release adds a browser playground that runs the QBE-Go compiler
locally as WebAssembly. It also adds the playground build and smoke-test hooks
to CI and a GitHub Pages deployment workflow.

### Added

- Browser WebAssembly playground under `web/`, with target selection,
  optimization/debug toggles, QBE examples, copy/download, and a local
  `qbe-dev playground -serve` workflow.
- GitHub Pages deployment workflow for the playground.

## [v0.15.0] - 2026-12-09

This minor release completes the public API audit for v1.0. Every export in the
supported public packages is documented, target internals are no longer public,
and a test now enforces documentation. The exported surface was cleaned up
before the v1.0 freeze.

### Changed

- Completed the public API documentation audit: every exported package,
  type, function, method, field, variable, and constant now has a Go doc
  comment.
- Added an `internal/apidoc` test that fails when a supported public package
  gains an undocumented export.
- Unexported target-internal ARM64/AMD64 state (`CurrentGlobals`, pending
  comparison state) and ARM64 ABI classification constants that were never
  usable outside the target.
- Documented the recommended embedding entry points in `docs/stability.md`.

### Removed

- Removed the unused `ir.GetTyp` stub and the unused `ir.ConZ` convenience
  variable.
- Removed unused ARM64 register-bound helpers (`GPR0`, `NGPR`, `FPR0`, `NFPR`).

## [v0.14.1] - 2026-12-09

Performance patch for large legacy inputs. Register-coloring output and corpus
code size are unchanged.

### Changed

- Register coloring now tracks saturation and available-color counts
  incrementally instead of recomputing set cardinalities for every active group.
  This trims coloring work on large legacy BF inputs while preserving color
  choices.

## [v0.14.0] - 2026-12-09

This minor release adds a CI performance gate and the project policies needed
before v1.0. Compiler code generation is unchanged.

### Added

- `qbe-dev bench budget` measures corpus `.text` size and compile work against
  C QBE, with configurable ceilings. CI runs the full budget on macOS ARM64 and
  a deterministic AMD64 size budget on Linux. Compile work uses interleaved
  child-process CPU time to reduce shared-runner noise.
- `CONTRIBUTING.md`, `SECURITY.md`, GitHub issue/PR templates, and
  `docs/stability.md` documenting the public API, semver policy, target support,
  and v1.0 criteria.
- Private vulnerability reporting is enabled for the repository.

## [v0.13.1] - 2026-12-09

This patch release focuses on compile-time efficiency, CI hardening, and
documentation. It cuts legacy BF compile work to roughly 1.5x C QBE, pins all
GitHub Actions to commit SHAs, and reorganizes the README into a focused landing
page with detailed guides under `docs/`.

### Added

- Compile-time benchmarks for the large legacy `_bf99` and `_bfmandel` inputs.
- `docs/architecture.md`, `docs/targets-and-abi.md`, `docs/testing.md`,
  `docs/performance.md`, `docs/library.md`, and `docs/compatibility.md` for
  detailed reference material.

### Changed

- Reduced legacy BF compile work from roughly 2x C QBE to about 1.5–1.8x by
  avoiding O(blocks*temps) SSA rename snapshots, reusing liveness/spill
  bitsets, allocating interference rows in one backing matrix, and scanning
  only uncolored groups during register coloring.
- Reworked the README into a shorter, task-oriented introduction with a quick
  start, target matrix, performance summary, and links to the detailed docs.
- All GitHub Actions are pinned to commit SHAs. The local macOS runner is used
  only for trusted same-repository PRs; fork and bot PRs use GitHub-hosted
  macOS.

### Fixed

- `qbe-go -o /dev/null` is accepted again; output is discarded instead of
  failing during atomic-file setup.

## [v0.13.0] - 2026-12-08

This release closes the remaining QBE 1.3 `common` data and debug metadata gaps.
Common symbols now emit correct `.comm` directives, and `dbgfile`/`dbgloc`
locations are preserved into `.file`/`.loc` output on ARM64 and AMD64.

### Added

- `common data` definitions now emit real `.comm` symbols with the QBE
  zero-initialization and alignment rules, including Mach-O's log2 alignment
  encoding.
- `dbgfile`/`dbgloc` metadata is carried through the IR and emitted as
  `.file`/`.loc` directives on ARM64 and AMD64; `-g` source-line output is also
  available on AMD64.

### Fixed

- Debug metadata is preserved from QBE input instead of being discarded during
  parsing.

### Changed

- macOS CI for same-repository PRs now runs on a local Apple-silicon runner;
  fork PRs continue to use GitHub-hosted macOS.

## [v0.12.0] - 2026-12-08

This release completes the Hare frontend integration. QBE-Go now compiles the
full harec runtime and passes all 39 tests in Hare's own test suite on Linux
AMD64 and Linux ARM64. It also adds QBE 1.3 section, debug-directive, and
sub-word ABI support, fixes several ABI, SSA, register-allocation, and AMD64
code-generation issues, and reduces the 59-test corpus to 13,015 B on AMD64 and
13,292 B on ARM64.

### Added

- QBE 1.3 linkage support: `section` directives with flags and `export`,
  `dbgfile`, `dbgloc`, and signed/unsigned sub-word ABI classes.
- `test/harec`: opt-in Hare integration suite. It compiles real Hare source
  with harec, runs the QBE through QBE-Go, links a C driver, and executes the
  result. CI builds pinned harec and runs the full 39-test Hare suite on Linux
  AMD64 and ARM64. Both architectures pass all 39 tests.
- Register allocation now retries with targeted additional spills when graph
  coloring cannot cover a physical-register clique.

### Fixed

- ABI lowering removes dead parameter copies before register allocation, so an
  unused aggregate parameter cannot clobber a live argument register.
- Functions with incoming stack arguments keep a frame base even when they have
  no other frame traffic.
- AMD64 `extuw` results, variable shift counts, and constant-index folded
  addresses no longer emit invalid register-width combinations.
- SSA construction fills a phi argument for every predecessor, and verification
  rejects incomplete or duplicate phi predecessor lists.
- DCE refreshes liveness before deciding that a definition is dead.

### Changed

- Post-ABI dead-code cleanup and the AMD64 fixes reduce the 59-test corpus text
  total to 13,015 B on AMD64 and 13,292 B on ARM64.

## [v0.11.0] - 2026-12-08

This release adds end-to-end cproc integration and the QBE compatibility work it
exposed. QBE-Go now compiles real C output from cproc and passes cproc's golden
QBE corpus on Linux AMD64 and Linux ARM64.

### Added

- `test/cproc`: opt-in integration suite that compiles C with cproc, runs the
  generated QBE IR through QBE-Go, and executes the result. CI builds a pinned
  cproc revision on Linux AMD64 and ARM64 and runs the suite there.
- `qbe-go` accepts the C QBE target spelling `amd64_sysv` as an alias for
  `amd64`, allowing cproc and other QBE-compatible drivers to use it directly.

### Fixed

- The parser accepts cproc/QBE constructs used by real frontends: `extern`
  symbol qualifiers, quoted symbols, multiple values per data item, float data
  literals, symbol-plus-offset data initializers, sized dark types, `hlt`, and
  `thread export data` ordering.
- AMD64 and ARM64 cast/extension instructions materialize constant operands
  into registers instead of emitting invalid immediates.
- CFG simplification retargets predecessors correctly when removing a chain of
  empty blocks.
- Data strings are emitted with unambiguous octal escapes, preserving frontend
  byte sequences such as `\012` and `\000`.

## [v0.10.0] - 2026-12-08

This release promotes macOS ARM64, Linux ARM64, and Linux/System V AMD64 to
production-supported status. Generated code now works in PIE executables and
startup-loaded shared libraries on all three targets, including external data
and initial-exec TLS. The 59-test corpus stays smaller than C QBE 1.3 on both
architectures, and runtime remains at parity.

### Added

- AMD64 PIE and shared-library support: exported/external data and address
  references use GOTPCREL, TLS uses initial-exec, and regression tests cover
  shared-library PIC and external TLS.
- ARM64 PIE and shared-library support: exported/external address references
  use GOT page relocations while local symbols stay direct. Regression tests
  cover exported data, thread-local data, external data, and external TLS in
  shared libraries.

### Changed

- AMD64 is promoted from an experimental target to a supported Linux/System V
  target.
- ARM64 and AMD64 are now documented as production-supported targets for
  macOS/Linux ARM64 and Linux/System V AMD64 respectively. Targets can
  pre-register symbol definitions so local function addresses use direct
  relocations even when the function is emitted later.

## [v0.9.0] - 2026-12-08

This release consolidates development tooling into a single Go CLI, improves
the production CLI, and completes the AMD64 performance pass. On the 59-test
corpus, AMD64 now emits 13,230 B of text versus 13,248 B for C QBE 1.3, with
runtime parity and BF compile work reduced from ~4.8–5.1x to ~2.0–2.2x.

### Added

- `cmd/qbe-dev`: unified developer CLI with `test`,
  `bench corpus|size|time|runtime|all`, and `example` subcommands. Object-size
  comparisons read ELF/Mach-O sections directly with Go's `debug` packages.

### Changed

- The production CLI now lives under `cmd/qbe-go`; the module root contains
  only library and tooling packages.
- Replaced the shell/Python comparison and demo scripts with the Go
  `cmd/qbe-dev` tool and shared `internal/devtool` helpers.
- The `qbe-go` CLI now supports stdin/stdout through `-`, atomic `-o` file
  writes, `-O0`/`-O1`, target listing with `-targets` or `-t ?`, and cleaner
  usage/error exit codes.
- AMD64 uses direct GPR call arguments (staging only FP/SSE values), shorter
  constant materialization, and push/pop callee-save sequences. The corpus
  `.text` total drops from 18,652 B to 15,918 B against C QBE.
- AMD64 now pools floating-point constants, omits frame setup for leaf
  functions, folds scaled address arithmetic into `leaq`, uses compact
  overlap-safe `rep movsb` blits, fuses integer compare/branch pairs, and
  compares against zero with `test`.
- AMD64 ABI-generated copies expand to inline non-overlapping moves, and calls
  with at most one floating-point argument skip memory staging.
- AMD64 raises the GPR spill limit from 8 to 9 after the call/ABI changes.
  The corpus `.text` total is now 13,230 B, slightly smaller than C QBE, with
  a 0.95x geometric mean.
- Spilling and physical-conflict scans now walk live bitsets instead of every
  temporary, and boundary-pressure scratch sets are reused. Compile work on
  the legacy `_bf99`/`_bfmandel` inputs drops from ~4.8–5.1x C QBE to
  ~2.0–2.2x.

## [v0.8.1] - 2026-12-08

This patch fixes two robustness issues found after the v0.8.0 release. The
spill reload cache is bounded so high-pressure loops stay colorable, and SCCP
lattice states only move upward so non-SSA cyclic definitions terminate. The
upstream `_chacha20` and `_gcm2` stress inputs now compile and assemble on
both backends.

### Fixed

- The spill pass bounds block-local reload caching per register class, so
  spilled values cannot defeat the pressure limit and leave the graph
  uncolorable. This fixes AMD64 compilation of `_chacha20.ssa`.
- SCCP merges new lattice states with the current state, keeping values on the
  `Top -> Con -> Bot` lattice. Non-SSA self-redefinitions such as
  `%x = add %x, 1` no longer loop forever; `_gcm2.ssa` is compile-tested.

## [v0.8.0] - 2026-12-08

This release promotes the experimental AMD64 backend to a corpus-validated
Linux/System V target. It now covers scalar and aggregate ABI, variadics,
`env`, local-exec TLS, dynamic stack allocation, casts, and blits, and passes
all 59 non-underscore upstream QBE tests on x86_64. ARM64 remains the primary
target with unchanged runtime parity and object sizes.

### Added

- Linux/System V AMD64 target (`-t amd64`): scalar integer/float operations,
  SysV aggregate arguments and returns (register and memory), variadic
  functions (`vastart`/`vaarg`), local-exec TLS, dynamic stack allocation,
  stack arguments, indirect calls, conversions, blits, and the upstream QBE
  corpus.

### Changed

- Register allocation and spilling now obtain register-file masks, allocation
  order, callee-saved sets, call clobbers, and spill limits from
  `arch.Target.Registers` instead of ARM64 constants in generic codegen.
- The AMD64 backend is split into focused files (`target`, `regs`, `abi`,
  `abi_agg`, `emit`, `emit_ins`, `isel`), matching the ARM64 layout.
- AMD64 call arguments are staged through the outgoing stack area so parallel
  moves and indirect call targets cannot be clobbered by ABI register setup.
  Float values live across calls spill because System V has no callee-saved
  XMM registers.
- The upstream corpus test package now selects ARM64 or AMD64 from the host
  architecture. Linux x86_64 CI runs the opt-in runtime corpus, including
  `dark.ssa`, in addition to the existing AMD64 smoke tests.

### Fixed

- SSA construction now gives comparison results the word class even though
  `ins.Cls` carries the operand class for emission.
- AMD64 materializes floating-point constants used as comparison or arithmetic
  operands, implements QBE's ordered NaN semantics for float comparisons, and
  loads global-address operands with `lea` instead of a memory access.


## [v0.7.1] - 2026-12-08

This patch improves generated ARM64 code: small add/sub immediates fold into
single instructions, and constants use `movn` when it is shorter than
`movz`/`movk`. This reduces object sizes and brings runtime parity closer to
C QBE.

### Changed

- The runtime comparison script reports child-process CPU time, which is more
  stable than wall-clock timing for sub-10 ms workloads.
- ARM64 small add/sub immediates fold into single instructions, and large
  constants use `movn` when it is shorter than a `movz`/`movk` sequence.

## [v0.7.0] - 2026-12-08

This release adds a validated Linux ARM64 ELF/AAPCS64 target, cuts compile-time
allocation churn, and makes C QBE comparisons reproducible. It also fixes
CFG/SSA and emitter bugs found by the expanded Linux and runtime test surface.

### Added

- One-command `scripts/demo.sh` example.
- `scripts/compare-qbe-object-size.sh` for reproducible C QBE object-size
  comparisons.
- `scripts/compare-qbe-compile-time.sh` for reproducible compile-time
  comparisons against the C QBE reference.
- Linux ARM64 ELF target (`-t arm64`): AAPCS64 variadic functions, initial-exec
  TLS, `.type`/`.size` metadata, and non-executable stack notes.
- Native `ubuntu-24.04-arm` CI job for compile, assemble, and runtime tests.
- The semantic, differential, ABI, regalloc, and frontend integration suites
  now run on Linux ARM64 as well as macOS.
- Pipeline fuzzing exercises both Mach-O and ELF emission targets.
- `scripts/compare-qbe-runtime.sh` for output-checked execution-time
  comparisons against C QBE.
- Linux arm64 release archives alongside darwin/arm64, with a combined
  `SHA256SUMS` file.

### Changed

- Structural and SSA verification now share one scan; block membership uses
  dense RPO IDs and dominance checks use precomputed tree intervals.
- SSA verification runs at preparation, allocation promotion, and before
  lowering; structural verification still runs after every stage.
- SCCP skips CFG-wide reanalysis when it does not remove an edge or block.
- Register allocation reuses the liveness produced by ABI lowering, skips the
  builder's reserved placeholder temporaries, and stores interference and
  coalescing data in dense node-indexed arrays.
- Liveness, predecessor lists, and use lists reuse their backing storage across
  rebuilds instead of reallocating every pass.
- GVN uses comparable struct keys instead of formatted strings, and memory
  alias definitions use a dense slice instead of a hash map.
- ABI lowering rewrites blocks in place, spill rewriting is skipped when no
  value spills, and parser-created functions reserve enough temp capacity to
  avoid repeated slice growth.
- The lexer takes an ASCII fast path for whitespace, identifiers, numbers, and
  strings instead of decoding UTF-8 for every character.
- The ARM64 harness selects `arm64_apple` on macOS and Linux ELF/AAPCS64
  elsewhere, and the runtime corpus now runs on Linux ARM64.
- Phi-free non-SSA input with cross-block redefinitions now goes through full
  SSA construction instead of being treated as one value.
- The object-size comparison script now reports ELF `.text` sizes on Linux as
  well as Mach-O `__TEXT,__text` sizes on macOS.
- CI runs on pull requests only; `main` requires a PR and the five CI checks
  before merge.

### Fixed

- Stores of constants or symbol addresses to symbols no longer materialize the
  value and the address through the same scratch register.
- Blocks ended by a return now clear successors left by an earlier fallthrough
  or jump, and SCCP ignores out-of-range block references from malformed IR.

## [v0.6.0] - 2026-12-07

This release tightens generated code and broadens runtime coverage: CFG
cleanup, immediate/swapped compares, a smaller call-live callee-saved budget,
safer allocation promotion, and lower register-allocation overhead.

### Added

- Empty-block bypass and single-predecessor CFG merging after register
  allocation.
- Immediate and swapped integer compare operands for smaller ARM64 output.
- Semantic/differential coverage for allocation-backed loops, blits, branch
  phis, and pointer-call memory access (36 generated cases).
- New parser and pipeline fuzz seeds for those memory and loop shapes.

### Changed

- Allocation promotion now reconstructs SSA only for newly promoted fields,
  preserving existing phis and loop-carried values.
- Call-live callee-saved allocation is capped more tightly to reduce
  prologue/epilogue save traffic on small functions.
- Register-allocation coalescing allocates member lists lazily, reducing
  compile-time allocations.

### Fixed

- Allocation promotion now works for loops that already contain phis; it
  reconstructs SSA only for the newly promoted fields.

## [v0.5.0] - 2026-12-05

This release focuses on backend quality: global register allocation with copy
coalescing, stack-slot promotion, alias-aware memory optimization, blit
lowering, constant-memory folding, and branch cleanup.

### Added

- Block-local store-to-load forwarding and dead-store elimination.
- Offset- and width-sensitive alias invalidation for memory GVN.
- `-dump-ir` tooling with QBE-like IR output after every pipeline stage.
- Spill-slot reuse for non-interfering live ranges.
- Per-block reload caching for spilled values.
- Global interference-graph register allocator with copy coalescing.
- Direct phi-edge copies when sources do not overlap destinations; snapshots
  are emitted only for swaps and cycles.
- Call-live values remain in callee-saved registers when they fit, instead of
  always being spilled.
- Block-local non-SSA repeated definitions are split into fresh SSA names.
- Small non-overlapping `blit` operations are expanded into load/store pairs.
- Constant-byte dataflow through local allocations folds fully covered loads.
- Non-escaping scalar and field allocations are promoted to SSA values.
- Parameter-pointer alias roots, escape-aware local-allocation aliases, and
  offset-sensitive forwarding improve load/store optimization.
- Branches to the following block are elided, and fused conditional branches
  use inverted conditions for fallthrough.

### Fixed

- Include jump operands in spill-slot interference so reused slots cannot
  corrupt branch or return values.
- Compare block In/Out pressure separately instead of summing them, avoiding
  unnecessary spills at loop headers where the live sets are disjoint.
- Model call argument registers and incoming ABI registers as physical live
  ranges, preventing copies from being coalesced with a register that is
  clobbered before the value is used.

## [v0.4.0] - 2026-12-04

### Added

- Cross-block available-load memory GVN using conservative alias roots.
- SCCP constant branch folding and unreachable-block elimination.

## [v0.3.0] - 2026-12-04

### Added

- `qbe-go -version`, `qbe-go -g` source line directives, and a tag-triggered
  release workflow that builds the darwin/arm64 archive and checksums.
- Parser and full-pipeline fuzz targets with regression corpus support.
- Deterministic semantic random-program tests with an expected-result oracle.
- Differential tests comparing the optimized and lowering-only pipelines.
- High-register-pressure spill/register-allocation stress tests.
- ABI conformance tests for ten arguments, mixed integer/floating arguments,
  and mixed register/stack arguments.
- Coverage CI job and a nightly fuzz workflow.
- `pipeline.Options` for disabling optimizations or verification.
- Structural IR verification after every pipeline stage, plus strict SSA
  verification while the function is in SSA form.
- Block-local alias-aware load CSE in GVN.
- SCCP in the default pipeline, including word-width signed constant folding.
- Integer identity peepholes (`add 0`, `mul 1`, shifts by zero, and related
  operations).
- Register-allocation reservations for physical input registers and improved
  copy coalescing.

### Fixed

- Reject functions without blocks and guard GVN against a missing entry block,
  fixing a fuzzer-discovered nil dereference.
- Recompute liveness after ABI lowering so register allocation cannot overwrite
  incoming argument registers before their parameter copies.
- Interpret 32-bit constants correctly during SCCP folding.

## [v0.2.0] - 2026-12-04

### Added

- Aggregate type parsing and layout, including nested types, arrays,
  alignment, and data fields.
- AAPCS64 aggregate ABI: small structures in GPRs, HFAs in FPRs, large
  structures by reference, aggregate returns, and sret.
- Stack-passed aggregates, aggregate call results, and frame blobs for
  by-value struct arguments/parameters.
- `blit` lowering with overlap-safe forward/backward copying.
- Apple ARM64 variadic-call convention for the `...` marker, including
  variadic arguments passed in eight-byte stack slots.
- Original QBE aggregate/memory tests are now part of the compile and runtime
  suites (`abi1`–`abi9`, `mem1`–`mem3`), plus `isel5`, `echo`, `load2`, and
  `load3`.
- Variadic function definitions with `...`, `vastart`, and `vaarg` using the
  Apple ARM64 stack-based va_list convention.
- QBE `env` arguments through x9 (`Opare`/`Oarge`).
- Mach-O thread-local storage: `thread data`, `thread $sym` address access,
  TLS descriptors, and `__tlv_bootstrap`.
- Dynamic-size `alloc` via 16-byte-aligned stack adjustment.
- Enabled the upstream `env`, `tls`, `vararg1`, and `vararg2` tests.
- Compile-time benchmarks in `bench/`.
- Test-only language frontend harness and a Brainfuck reference frontend under
  `test/frontends/`, including a `bfc` command and a varied example corpus for
  terminal use.
- Shared `pipeline` package used by the CLI, tests, benchmarks, and frontends.
- GitHub Actions CI for macOS arm64 tests/runtime tests and Linux build checks.

### Changed

- GVN is now part of the default pipeline; it is restricted to pure
  non-memory expressions until alias analysis is available.
- The register allocator prefers caller-saved registers for values that do
  not cross calls, reducing prologue/epilogue save traffic.
- Spill costs include loop depth, and the safe register limits were raised to
  22 GPRs / 28 FPRs.
- `add base, constant` feeding a single load/store is folded into the memory
  instruction as an address offset.
- CopyProp is part of the default pipeline and runs before PhiElim. It only
  propagates single-definition temporaries, so loop-carried phi copies cannot
  make its copy map oscillate.
- PhiElim drops self-assignments and keeps snapshot-based parallel copies
  for swap-style edges.

### Fixed

- Recompute liveness after SSA renaming so DCE cannot delete cross-block
  definitions.
- Keep loop-carried values in a stable register across definitions.
- Emit branch fusion only for single-use comparisons and only at block end.
- Correct float register formatting, float constants, `fneg`, `fadd`/`fsub`/
  `fmul`/`fdiv`, float loads/stores, and FPR callee-save handling.
- Add missing load/store, extension, bitwise, shift, remainder, and
  float/integer conversion opcodes.
- Apply the Apple `_` symbol prefix consistently to references, data, and
  calls; use `@PAGE`/`@PAGEOFF` address syntax on Apple.
- Support more than eight parameters, stack arguments, and scalar ABI calls.
- Rewrite spilling with unique frame slots, correct negative offsets, jump
  argument reloads, caller-saved call-clobber handling, and boundary pressure.
- Parse data definitions, phis, fallthrough blocks, float literals, stores,
  typed calls, multiple load/store spellings, and constant-size `alloc`.
- Make parser errors recoverable and fail unsupported opcodes explicitly
  instead of emitting silently wrong assembly.
- Separate `undef` from constant zero.
- Fix parallel-copy ordering in phi elimination.
- Add original QBE test fixtures with safe compile/assemble tests and opt-in
  resource-limited runtime tests.

## [v0.1.0] - 2026-02-07

### Added

- **Core Infrastructure**:
  - Implemented complete QBE Intermediate Representation (IR) in Go (`ir` package).
  - Added SSA (Static Single Assignment) construction and destruction analysis.
  - Implemented Control Flow Graph (CFG) and Dominator Tree analysis.

- **ARM64 Backend**:
  - Full ARM64 code generation support (`arch/arm64`).
  - ABI compliant function calls (AAPCS64), including HFA support.
  - Efficient stack frame management (prologue/epilogue).
  - Support for `fmov`, `fcvt`, and other floating-point operations.

- **Code Generation**:
  - **Register Allocation**: Implemented Linear Scan allocator with Copy Coalescing (`codegen/rega.go`).
  - **Spilling**: Automatic spill code generation for high register pressure.
  - **Data Sections**: Support for emitting global data (strings, constants).

- **Optimizations**:
  - **DCE**: Iterative Dead Code Elimination (`opt/dce.go`).
  - **GVN**: Scoped Global Value Numbering (`opt/gvn.go`).

- **Developer Experience**:
  - **Builder API**: Fluent, type-safe Go API for constructing IR (`builder` package).
  - **Testing**: Integration test suite with C interoperability (`test/`).
  - **Documentation**: Comprehensive README with architecture overview and examples.

### Fixed

- Resolved issues with stack alignment and variadic function calls (`printf`).
- Fixed symbol resolution for global data sections.

### Architecture

- Pure Go implementation with zero external dependencies.
- Modular design allowing easy addition of new targets (e.g., AMD64, Wasm).
