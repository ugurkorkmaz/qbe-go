# Benchmarks

Compile-time benchmarks use the same phases as the CLI:

```sh
go test ./bench -bench . -benchmem
```

Representative results on an Apple M1 (darwin/arm64), Go 1.27:

```text
BenchmarkParseMandel-8       66004 ns/op   45776 B/op    151 allocs/op
BenchmarkCompileMandel-8    287833 ns/op  233680 B/op   2332 allocs/op
BenchmarkCompileSpill1-8    243730 ns/op  199164 B/op   1856 allocs/op
BenchmarkCompileGVNLoop-8     78580 ns/op   90111 B/op    767 allocs/op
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
Prepare -> Simplify -> SCCP -> GVN -> MemoryOpt -> DCE -> CopyProp -> PhiElim
        -> Spill -> ABI0 -> RegAlloc -> Emit
```

Constant-size address additions feeding a single load/store are folded into
the memory instruction by `Simplify`. Call-live values stay in callee-saved
registers when they fit, while the allocator still prefers caller-saved
registers for values that do not cross calls.
