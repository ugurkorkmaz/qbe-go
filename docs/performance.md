# Performance

QBE-Go is compared with C QBE 1.3 on an Apple M1 development machine
(darwin/arm64, Go 1.27.4). Absolute numbers are machine-specific; ratios are the
useful signal. All ratios are **QBE-Go / C QBE**, so lower is better.

## Reproducing the measurements

The developer CLI builds QBE-Go once and compares it with a C QBE binary. Object
sizes are read directly from ELF/Mach-O files with Go's `debug` packages; no
external `size`, `awk`, or Python helpers are needed.

```sh
go run ./cmd/qbe-dev bench size   -qbe /opt/homebrew/bin/qbe
go run ./cmd/qbe-dev bench time   -qbe /opt/homebrew/bin/qbe
go run ./cmd/qbe-dev bench runtime -qbe /opt/homebrew/bin/qbe
go run ./cmd/qbe-dev bench corpus -qbe /opt/homebrew/bin/qbe
go run ./cmd/qbe-dev bench all    -qbe /opt/homebrew/bin/qbe
```

Useful flags include `-iters`, `-target`, `-qbe-go`, and `-cc`. Run
`go run ./cmd/qbe-dev bench <command> -h` for details.

## CI performance budget

`bench budget` turns the measurements into a regression gate. It compares the
corpus `.text` total and compile work against C QBE and fails when a ceiling is
exceeded:

```sh
go run ./cmd/qbe-dev bench budget -qbe /path/to/qbe
```

Default ceilings:

| Check | Default |
|---|---:|
| Corpus `.text` ratio | **1.05x** |
| Normal SSA compile work | **2.00x** |
| `_bf99` compile work | **2.40x** |
| `_bfmandel` compile work | **2.40x** |

The compile-work check uses child-process CPU time and alternates Go and C QBE
runs. That makes the ratio much less sensitive to scheduler noise than wall
time. The size check is deterministic.

CI runs the full budget on the macOS ARM64 job. The Linux AMD64 job runs the
size-only check (`-skip-time`) because shared-runner timing is less stable.
Override any ceiling with `-max-size`, `-max-normal`, `-max-bf99`, or
`-max-bfmandel`; use `-skip-size` or `-skip-time` for focused runs.

The Go microbenchmarks are in `test/bench/`:

```sh
go test ./test/bench -bench . -benchmem
```

## Code size

The 59-test ARM64 corpus emits:

| | QBE-Go | C QBE 1.3 | Ratio |
|---|---:|---:|---:|
| ARM64 `.text` | **13,292 B** | 15,904 B | **0.84x** |
| AMD64 `.text` | **13,027 B** | 13,248 B | **0.98x** |

On ARM64, 44 tests are smaller, 7 are equal, and 8 are larger. The ARM64
advantage comes from global register allocation, copy coalescing, address
folding, allocation promotion, and CFG cleanup. The AMD64 result is close to
parity because the backend uses a more conservative scalar and aggregate
lowering path.

Representative ARM64 results:

| Workload | QBE-Go | C QBE 1.3 |
|---|---:|---:|
| `mandel` | 332 B | 352 B |
| `collatz` | 188 B | 236 B |
| `spill1` | 256 B | 296 B |
| `tls` | 648 B | 728 B |
| `load2` | 80 B | 188 B |
| `vararg2` | 2,236 B | 2,596 B |

On Linux ARM64, ELF `.text` sizes are smaller or equal except for `tls`
(508 B vs 448 B, due to the initial-exec sequence). `load2` is 80 B vs 188 B,
`load3` 112 B vs 148 B, and `vararg2` 4,796 B vs 5,536 B.

## Runtime

Runtime comparisons use generated binaries linked by `cc`; output parity is
checked before timing. On both targets, representative workloads are at parity:

- Integer/float kernels, `mandel`, `collatz`, `queen`, `vararg2`, `tls`, `ifc`,
  and `_bf99` are approximately **1.0x** C QBE.
- `_bfmandel` is roughly **1.02x–1.03x** on macOS and Linux.
- Very short workloads are dominated by process startup.

The exact numbers depend on the host, C compiler, and CPU governor. Use
`bench runtime` to measure your own environment.

## Compile time

The backend is fast on normal SSA input. The `bench time` command separates
process startup from compile work by subtracting an empty-function floor.

| Measurement | QBE-Go | C QBE 1.3 | Ratio |
|---|---:|---:|---:|
| Total compile work | 75.9 ms | 48.8 ms | **~1.5x** |
| `_bf99` compile work | 12.9 ms | 7.1 ms | **~1.8x** |
| `_bfmandel` compile work | 58.9 ms | 37.5 ms | **~1.6x** |

The total includes process startup. Go's startup floor is higher than C QBE's,
so individual small functions look slower even when compile work is at parity.
The `sum`, `mandel`, `spill1`, and `load2` compile-work ratios hover around
1.0x–1.1x.

### Microbenchmarks

| Benchmark | Time | Memory | Allocations |
|---|---:|---:|---:|
| `BenchmarkParseMandel` | 23.3 µs/op | 33.3 KB/op | 149 |
| `BenchmarkCompileMandel` | 107.9 µs/op | 107.8 KB/op | 1,085 |
| `BenchmarkCompileSpill1` | 106.5 µs/op | 110.0 KB/op | 1,135 |
| `BenchmarkCompileGVNLoop` | 24.4 µs/op | 36.1 KB/op | 299 |
| `BenchmarkCompileBF99` | 10.5 ms/op | 6.36 MB/op | 39,680 |
| `BenchmarkCompileBFMandel` | 51.3 ms/op | 26.0 MB/op | 169,392 |

The benchmark pipeline matches the CLI exactly:

```text
Prepare -> SplitBlockLocalDefs -> Simplify -> SCCP -> LowerBlits
        -> FoldConstantMemory -> SCCP -> GVN -> MemoryOpt -> PromoteAllocs
        -> DCE -> CopyProp -> PhiElim -> Spill -> ABI0
        -> RegAlloc -> SimplifyCFG -> Emit
```

## Why the output is compact

- **Global register allocation.** Interference graph coloring with copy
  coalescing, global liveness, and precolored ABI registers.
- **Call-live allocation.** A small callee-saved budget keeps the hottest
  call-live values in registers while the rest are spill-costed.
- **Loop-aware spilling.** Spill costs include loop depth and use/def
  information; the safe limits are 22 GPRs / 28 FPRs.
- **Stack-slot promotion.** Non-escaping scalar and field allocations become
  SSA values; store-only allocations are removed.
- **Alias-aware memory optimization.** Parameter roots, local-allocation escape
  analysis, offset-sensitive invalidation, and constant-byte folding.
- **Blit lowering.** Small non-overlapping blits become load/store pairs before
  GVN and memory folding.
- **CFG cleanup.** After register allocation has removed self-copies, empty jump
  blocks and redundant single-predecessor blocks are removed.
- **Compare lowering.** Integer compares use immediate operands and swap
  constant-left operands with the inverse condition.
- **Address folding and instruction fusion.** `add base, constant` becomes an
  addressing mode, and ARM64 `madd`/`msub` patterns replace separate
  multiply/add sequences where legal.
- **Branch cleanup.** Fallthrough branches are elided and fused conditional
  branches use inverted conditions where appropriate.

## Remaining compile-time work

Very large legacy non-SSA inputs remain the weakest point. The current
optimization work targets:

- SSA construction and renaming allocation;
- liveness and spill bitset reuse;
- interference-matrix allocation;
- register coloring scan cost;
- parser and SSA construction allocations.

Recent changes already reduced `_bfmandel` allocations from roughly 83 MB to
26 MB per compile and cut the total compile-work ratio from about 4.8x to
roughly 1.5x. Further work is tracked as a performance task rather than a
correctness issue.

## Historical code-size wins

The first optimization rounds established the current shape of the output. On
the v0.6.0 workload set:

| Workload | Before | After |
|---|---:|---:|
| `sum` | 20 ins / 403 B | 19 ins / 388 B |
| `mandel` | 88 ins / 1,885 B | 84 ins / 1,767 B |
| `collatz` | 54 ins / 1,155 B | 50 ins / 1,059 B |
| `spill1` | 82 ins / 1,418 B | 81 ins / 1,391 B |
| `tls` | 202 ins / 3,981 B | 202 ins / 3,981 B |
| `strspn` | 32 ins / 825 B | 29 ins / 675 B |
| `load2` | 20 ins / 382 B | 20 ins / 382 B |
| `load3` | 31 ins / 653 B | 28 ins / 579 B |
| `ldbits` | 21 ins / 558 B | 21 ins / 442 B |
| `ifc` | 100 ins / 2,814 B | 87 ins / 2,423 B |
| `queen` | 237 ins / 4,556 B | 229 ins / 4,361 B |
| `vararg2` | 671 ins / 13,417 B | 639 ins / 13,042 B |

`strspn` loses its entire fixed frame after allocation promotion, `load2` and
`load3` collapse their blits and then propagate the copied bytes, and `spill1`
keeps all 17 loop values in registers with no stack spills.
