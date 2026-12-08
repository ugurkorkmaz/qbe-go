# Benchmarks

Compile-time benchmarks use the same phases as the CLI:

```sh
go test ./bench -bench . -benchmem
```

Representative results on an Apple M1 (darwin/arm64), Go 1.27:

```text
BenchmarkParseMandel-8       21301 ns/op   32208 B/op    149 allocs/op
BenchmarkCompileMandel-8     503717 ns/op  108073 B/op   1087 allocs/op
BenchmarkCompileSpill1-8     556958 ns/op  111128 B/op   1173 allocs/op
BenchmarkCompileGVNLoop-8    188500 ns/op   37896 B/op    315 allocs/op
BenchmarkCompileBF99-8     14141317 ns/op 6354776 B/op  39681 allocs/op
BenchmarkCompileBFMandel-8 52351383 ns/op 25966796 B/op 169398 allocs/op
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
- `_bf99` / `_bfmandel`: large legacy non-SSA frontend output.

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
