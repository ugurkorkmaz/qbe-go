# Benchmarks

Compile-time benchmarks use the same phases as the CLI:

```sh
go test ./bench -bench . -benchmem
```

Representative results on an Apple M1 (darwin/arm64), Go 1.27:

```text
BenchmarkParseMandel-8       65837 ns/op   45776 B/op    151 allocs/op
BenchmarkCompileMandel-8    293668 ns/op  243284 B/op   2340 allocs/op
BenchmarkCompileSpill1-8    249835 ns/op  202886 B/op   1867 allocs/op
BenchmarkCompileGVNLoop-8     80221 ns/op   94769 B/op    776 allocs/op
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
        -> DCE -> CopyProp -> PhiElim -> Spill -> ABI0 -> RegAlloc -> Emit
```

Constant-size address additions feeding a single load/store are folded into
the memory instruction by `Simplify`. Small non-overlapping blits become
loads/stores, constant bytes propagate through local allocations, and
non-escaping allocations are promoted to SSA. Call-live values stay in
callee-saved registers when they fit, while the allocator still prefers
caller-saved registers for values that do not cross calls.
