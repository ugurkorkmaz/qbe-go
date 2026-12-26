# Benchmarks

Compile-time benchmarks use the same phases as the CLI:

```sh
make bench                              # go test ./test/bench -bench . -benchmem
```

Representative results on an Apple M1 (darwin/arm64), Go 1.27:

```text
BenchmarkParseMandel-8       23342 ns/op   33280 B/op    149 allocs/op
BenchmarkCompileMandel-8    107871 ns/op  107842 B/op   1085 allocs/op
BenchmarkCompileSpill1-8    106524 ns/op  109992 B/op   1135 allocs/op
BenchmarkCompileGVNLoop-8    24424 ns/op   36148 B/op    299 allocs/op
BenchmarkCompileBF99-8     10520000 ns/op 6358000 B/op  39680 allocs/op
BenchmarkCompileBFMandel-8 51300000 ns/op 25973000 B/op 169392 allocs/op
```

Runtime behavior is covered by the opt-in harness in the parent `test` package:

```sh
QBE_RUNTIME=1 go test ./test -run TestOriginalRuntime -v
```

Performance ceilings are checked by the developer CLI:

```sh
go run ./cmd/qbe-dev bench budget -qbe /path/to/qbe
```

This compares corpus `.text` size and compile work with C QBE and fails when a
ceiling is exceeded. See `../../docs/performance.md` for the default budgets and
the CI integration.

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
