# Benchmarks

Compile-time benchmarks use the same phases as the CLI:

```sh
go test ./bench -bench . -benchmem
```

Representative v0.6.0 results on an Apple M1 (darwin/arm64), Go 1.27:

```text
BenchmarkParseMandel-8       40625 ns/op   45776 B/op    151 allocs/op
BenchmarkCompileMandel-8    183326 ns/op  243176 B/op   2230 allocs/op
BenchmarkCompileSpill1-8    155473 ns/op  202704 B/op   1809 allocs/op
BenchmarkCompileGVNLoop-8     50351 ns/op   94492 B/op    707 allocs/op
```

Runtime behavior is covered by the opt-in harness in `../test`:

```sh
QBE_RUNTIME=1 go test ./test -run TestOriginalRuntime -v
```

The benchmark workloads used during optimization were:

- `sum`: a hot integer loop.
- `fib`: recursive calls with argument passing.
- `gvnloop`: redundant arithmetic inside a loop.
- `spill1`: high register pressure and spilling.
- `mandel` / `collatz` / `strspn`: mixed memory and control-flow code.

The optimization pass currently enabled in the CLI pipeline is:

```text
Prepare -> SplitBlockLocalDefs -> Simplify -> SCCP -> LowerBlits
        -> FoldConstantMemory -> SCCP -> GVN -> MemoryOpt -> PromoteAllocs
        -> DCE -> CopyProp -> PhiElim -> Spill -> ABI0 -> RegAlloc
        -> SimplifyCFG -> Emit
```

Constant-size address additions feeding a single load/store are folded into
the memory instruction by `Simplify`. Small non-overlapping blits become
loads/stores, constant bytes propagate through local allocations, and
non-escaping allocations are promoted to SSA. A small call-live callee-saved
budget keeps hot values in registers, while the rest are spill-costed. Register
allocation coalescing also allocates its group member lists lazily.
