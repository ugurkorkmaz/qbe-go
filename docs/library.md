# Library Usage

QBE-Go exposes its pipeline as ordinary Go packages. You can use the parser and
backend directly, or construct IR programmatically with the builder.

## Compile parsed `.ssa` input

This mirrors the CLI and is the recommended embedding path for text input:

```go
package main

import (
	"bytes"
	"log"
	"os"

	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/pipeline"
)

func compileFile(path string) ([]byte, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	target := &arm64.ARM64Target{Apple: true}
	var out bytes.Buffer
	target.Out = &out

	if err := pipeline.CompileSSA(src, target); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func main() {
	asm, err := compileFile("input.ssa")
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("out.s", asm, 0o644); err != nil {
		log.Fatal(err)
	}
}
```

For Linux ARM64, use `&arm64.ARM64Target{Apple: false}`. For Linux AMD64, use
`&amd64.AMD64Target{}`.

## Build IR with the builder

The builder is a small fluent API for creating IR in Go:

```go
import (
	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/builder"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

b := builder.NewBuilder("add")
b.Block("start")
a := b.Param(ir.Kw, "a")
c := b.Param(ir.Kw, "b")
b.Ret(ir.Kw, b.Add(ir.Kw, a, c))
f := b.Build()

// Builder IR is not SSA yet.
analysis.SSA(f)
```

After `analysis.SSA`, call `pipeline.CompileFunction(f, target)` and then
`target.Emit(f, globals)`. `Build` only establishes the initial block order and
predecessor lists; it does not construct SSA.

## Emitting multiple functions and data

The CLI emits global data first, then one section per function. A library user
has the same responsibilities:

1. Set `target.Out` before emitting anything.
2. Emit data before functions if generated code references global symbols.
3. Call `target.Emit` for each function in a stable order.
4. Treat an `Emit` error as fatal; unsupported opcodes are reported instead of
   silently producing wrong assembly.

## Analyses and custom passes

If you add a pass that changes blocks, phis, or liveness, recompute the relevant
analyses before the next stage. The important invariants are:

- Parsed `.ssa` input is already SSA; call `analysis.Prepare`.
- Builder input must go through `analysis.SSA`.
- `opt.CopyProp` runs before `opt.PhiElim`.
- Spill before ABI lowering; ABI lowering before register allocation.
- Verification can be disabled for profiling with
  `pipeline.Options{DisableVerification: true}`, but keep it enabled for normal
  use.

The complete pass order and stage responsibilities are documented in
[`architecture.md`](architecture.md).

## Choosing a target

| Target | Construction |
|---|---|
| macOS ARM64 | `&arm64.ARM64Target{Apple: true}` |
| Linux ARM64 | `&arm64.ARM64Target{Apple: false}` |
| Linux AMD64 | `&amd64.AMD64Target{}` |

The target object carries the output writer, register configuration, ABI
lowering, and emitter. See [`targets-and-abi.md`](targets-and-abi.md) for the
ABI coverage of each target.
