# QBE-Go

**QBE-Go** is a pure Go implementation of the [QBE Compiler Backend](https://c9x.me/compile/).
It is designed as a lightweight, hackable compiler backend with no C dependencies.

The current focus is **Apple Silicon**: `darwin` + `arm64` using the
`arm64_apple` target. Other targets are not supported yet.

## Status

- Pure Go, no CGO.
- Complete-looking ARM64 pipeline for the supported subset:
  - `.ssa` text parser (functions, data, types, phis, fallthrough blocks,
    float literals, constants, calls, memory operations, `blit`, variadic
    definitions, `alloc`, and thread-local data).
  - CFG/dominator/liveness/SSA analyses.
  - DCE, GVN, copy propagation, phi elimination, madd/msub fusion, and
    address folding.
  - Register allocation, stack spilling, callee-saved GPR/FPR handling.
  - AAPCS64 scalar and aggregate argument passing:
    - small structures in GPRs,
    - homogeneous floating-point aggregates (HFA) in FPRs,
    - large structures by reference and sret returns,
    - stack arguments and variadic calls/definitions.
  - QBE extensions: `env` arguments and thread-local storage on
    `arm64_apple`.
- Original QBE tests are included in `test/`. The supported subset is compiled
  and assembled on every `go test` run; execution tests are opt-in and
  resource-limited.

Known unsupported features:

- The upstream `dark.ssa` stress test (QBE itself skips it on
  `arm64_apple`).
- Non-Apple ARM64 and all non-ARM64 targets (the `arch/amd64` package is a
  stub).

## Architecture

The project is structured as a library:

- **`ir`**: Intermediate representation definitions.
- **`builder`**: Fluent API for generating IR.
- **`parser`**: `.ssa` text frontend.
- **`analysis`**: CFG, dominance, liveness, SSA construction.
- **`opt`**: Optimization passes (DCE, phi elimination, GVN, etc.).
- **`codegen`**: Register allocation, spilling, frame layout.
- **`arch`**: Target implementations; `arch/arm64` is the supported backend.

## CLI Usage

```sh
go build -o qbe-go .
./qbe-go -o out.s input.ssa
cc out.s -o program
```

On macOS the default target is `arm64_apple`; use `-t arm64` for the
non-Apple ABI. The generated assembly expects the Apple naming convention
when `-t arm64_apple` is used.

Example input:

```qbe
export function w $add(w %a, w %b) {
@start
	%c =w add %a, %b
	ret %c
}
```

## Library Usage

For IR created with the builder, run the SSA construction pass:

```go
target := &arm64.ARM64Target{Apple: true}
analysis.SSA(f)
target.Simplify(f)
opt.DCE(f)
opt.CopyProp(f)
opt.PhiElim(f)
codegen.Spill(f, target)
target.ABI0(f)
codegen.NewRegAllocator(f, target).Allocate()
if err := target.Emit(f, globals); err != nil {
	log.Fatal(err)
}
```

For text parsed with `parser`, the input is already SSA and may contain
explicit phi nodes. Use `analysis.Prepare(f)` instead of `analysis.SSA(f)`.

## Testing

Default tests are safe: they compile 58 selected original QBE `.ssa` tests to
assembly and assemble them with `cc -c`, but do not execute generated
binaries.

```sh
go test ./...
```

Runtime tests are opt-in. They execute 57 generated binaries with a 3-second
timeout, a CPU limit, and capped output:

```sh
QBE_RUNTIME=1 go test ./test -run TestOriginalRuntime -v
```

Compile-time benchmarks are available under `bench/`:

```sh
go test ./bench -bench . -benchmem
```

`queen.ssa` is compiled and assembled but intentionally excluded from the
runtime set because it is too slow for the default runtime budget. `dark.ssa`
is excluded because upstream QBE skips it on `arm64_apple`.

## Comparison with C QBE

| Feature | Original QBE (C) | QBE-Go |
|---------|------------------|--------|
| Language | C99 | Go |
| Input | `.ssa` text | `.ssa` text + Builder API |
| Targets | AMD64, ARM64, RISC-V | ARM64 Apple (`arm64_apple`) |
| Dependencies | libc | Go standard library |
| Aggregate ABI | Full | Scalar/HFA/large structures and sret |
| Variadic functions | Full | Calls and definitions (`vastart`/`vaarg`) |
| TLS / env | Full | `arm64_apple` TLS and QBE `env` |

## Acknowledgements

Huge thanks to **Quentin Carbonneaux** for creating the original
[QBE](https://c9x.me/compile/). Its design remains a model of compact,
hackable compiler engineering.

The project is licensed under the Apache 2.0 License; see `LICENSE`.
