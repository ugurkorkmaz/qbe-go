# Benchmarks

Compile-time benchmarks use the same phases as the CLI:

```sh
go test ./bench -bench . -benchmem
```

Representative results on an Apple M1 (darwin/arm64), Go 1.27:

```text
BenchmarkParseMandel-8       65571 ns/op   45616 B/op    151 allocs/op
BenchmarkCompileMandel-8    246587 ns/op  181101 B/op   2064 allocs/op
BenchmarkCompileSpill1-8    342888 ns/op  301987 B/op   2057 allocs/op
BenchmarkCompileGVNLoop-8     46117 ns/op   41876 B/op    347 allocs/op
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
Prepare -> Simplify -> GVN -> DCE -> CopyProp -> PhiElim
        -> Spill -> ABI0 -> RegAlloc -> Emit
```

Constant-size address additions feeding a single load/store are folded into
the memory instruction by `Simplify`. Call-live values are spilled before
register allocation, so the allocator can prefer caller-saved registers and
avoid unnecessary callee-save prologue traffic.
