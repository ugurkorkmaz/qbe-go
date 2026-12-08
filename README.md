# QBE-Go

[![CI](https://github.com/ugurkorkmaz/qbe-go/actions/workflows/ci.yml/badge.svg)](https://github.com/ugurkorkmaz/qbe-go/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/ugurkorkmaz/qbe-go?sort=semver)](https://github.com/ugurkorkmaz/qbe-go/releases/latest)

**A pure-Go implementation of the QBE compiler backend for ARM64.**

QBE-Go translates QBE's compact `.ssa` intermediate representation into ARM64
assembly. It is written entirely in Go, has no CGO or third-party dependencies,
and is organized as a set of embeddable packages: parser, IR, analyses,
optimizations, register allocation, spilling, ABI lowering, and code emission.

The project is intentionally small enough to read end-to-end and hackable
enough to use as a compiler-backend playground. The primary target is
**`darwin/arm64` with the `arm64_apple` ABI**. The Linux ARM64 ELF target
(`arm64`, AAPCS64) shares the same backend, optimizations, and register
allocator and is validated by the same compile/assemble/runtime suite.

> **Project status:** active prototype, latest release **v0.13.0**. ARM64 is
> production-supported on macOS arm64 and Linux arm64; AMD64 is
> production-supported on Linux x86_64. The ARM64 pipeline passes the upstream
> corpus plus the `_gcm2` non-SSA stress case on both ARM64 hosts: **59
> compile/assemble tests** and **57 opt-in runtime tests**, including PIE
> executables and startup-loaded shared libraries. The Linux/System V AMD64
> target passes all 59 corpus tests plus the `dark` and `_chacha20` cases
> (**61 compile/assemble tests** and **58 opt-in runtime tests** on x86_64),
> including PIE executables and startup-loaded shared libraries. Its 59-test
> corpus text total is 13,015 B versus 13,248 B for C QBE 1.3, runtime is at
> parity, and legacy BF compile work is down to roughly 1.5–1.8x C QBE. The full
> 39-test Hare suite passes on both ARM64 and AMD64.

---

## Contents

- [Why QBE-Go?](#why-qbe-go)
- [Project Status](#project-status)
- [Quick Start](#quick-start)
- [CLI Reference](#cli-reference)
- [Compilation Pipeline](#compilation-pipeline)
- [Supported QBE Subset](#supported-qbe-subset)
- [The IR in 30 Seconds](#the-ir-in-30-seconds)
- [Library Usage](#library-usage)
- [ARM64 and Apple ABI](#arm64-and-apple-abi)
- [Code Generation](#code-generation)
- [Optimization Passes](#optimization-passes)
- [Testing](#testing)
- [Benchmarks](#benchmarks)
- [Performance Notes](#performance-notes)
- [Repository Layout](#repository-layout)
- [Limitations and Roadmap](#limitations-and-roadmap)
- [Development Workflow](#development-workflow)
- [Comparison with C QBE](#comparison-with-c-qbe)
- [FAQ](#faq)
- [Acknowledgements](#acknowledgements)
- [License](#license)

---

## Why QBE-Go?

QBE is a small, elegant compiler backend built around a typed SSA intermediate
language. QBE-Go brings that design to Go while keeping the implementation
approachable:

- **Pure Go, no CGO.** The compiler itself has no C dependency and no external
  Go modules.
- **Small, explicit IR.** A function is a list of basic blocks; a block contains
  phi nodes, straight-line instructions, and one terminator.
- **Real backend pipeline.** Parsing, SSA preparation, optimization, spilling,
  register allocation, ABI lowering, and assembly emission are all present.
- **Apple Silicon first.** Mach-O symbol naming, `@PAGE`/`@PAGEOFF` addressing,
  TLS descriptors, Apple variadic conventions, and AAPCS64 aggregate passing
  are implemented for `arm64_apple`.
- **Safe tests by default.** The normal test run never executes generated
  binaries. Runtime tests are opt-in and resource-limited.
- **Library-friendly.** Every stage is a package you can call directly or
  replace with your own implementation.

### At a glance

| | |
|---|---|
| **Latest release** | v0.13.0 |
| **Language** | Go 1.25.5+ |
| **Primary target** | `darwin/arm64`, target name `arm64_apple` |
| **Secondary target** | `linux/arm64`, target name `arm64` (ELF/AAPCS64) |
| **Supported target** | `linux/amd64`, System V (`amd64`) |
| **Input** | QBE `.ssa` text or the Go builder API |
| **Output** | ARM64 assembly (Mach-O/ELF) and Linux AMD64 assembly (ELF) |
| **Dependencies** | Go standard library only |
| **C compiler** | Only needed to assemble/link tests and generated programs |
| **License** | Apache 2.0 |

---

## Project Status

The primary supported path is Apple ARM64; Linux ARM64 uses the same backend with ELF/AAPCS64 conventions:

| Target | CLI name | Status |
|---|---|---|
| macOS on Apple Silicon | `arm64_apple` | **Primary target.** Compiled, assembled, and runtime-tested. |
| Linux on ARM64 | `arm64` | **Supported target.** ELF/AAPCS64 output, PIE executables, startup-loaded shared libraries, and initial-exec TLS. Compiled, assembled, and runtime-tested on `ubuntu-24.04-arm`. |
| Linux on x86_64 | `amd64` | **Supported System V target.** Scalar values, aggregates, stack arguments, variadic functions, initial-exec TLS, PIC data addressing, PIE executables, startup-loaded shared libraries, indirect calls, and the upstream corpus compile, assemble, and run on x86_64. Windows and general-dynamic TLS/dlopen remain future work. |
| Other architectures | — | Not implemented. |

The backend covers:

- Scalar integer, float, and double values.
- AAPCS64 scalar argument passing and returns.
- Aggregates: small GPR/FPR values, HFAs in FPRs, large values by reference,
  `sret`, and stack-passed aggregates.
- Variadic calls and variadic function definitions using Apple's stack-based
  `va_list` and the standard AAPCS64 register/stack `va_list`.
- `env` arguments through `x9`.
- Mach-O TLS descriptors and ELF initial-exec thread-local storage.
- Position-independent addressing for PIE executables and startup-loaded
  shared libraries on both ARM64 object formats.
- Constant-size and dynamic `alloc`.
- Original QBE aggregate/memory tests (`abi1`–`abi9`, `mem1`–`mem3`) plus
  selected extension tests (`env`, `tls`, `vararg1`, `vararg2`).
- Linux/System V AMD64: scalar integer/float calls, SysV aggregate
  classification (register and memory), `sret` returns, variadic functions,
  initial-exec TLS, PIE/shared-library data addressing, dynamic stack
  allocation, `blit`, conversions, and `env`.

Known exclusions and deliberate limitations are listed in
[Limitations and Roadmap](#limitations-and-roadmap).

---

## Quick Start

### Requirements

- Go **1.25.5 or newer**.
- macOS on Apple Silicon for `arm64_apple`, or Linux on ARM64 for `arm64`.
- A C compiler (`cc`, normally clang from Xcode Command Line Tools or GCC on
  Linux) to assemble and link generated assembly, and to run the test harness.

The compiler itself does not require a C compiler or CGO.

### Build

```sh
git clone https://github.com/ugurkorkmaz/qbe-go.git
cd qbe-go
go build -o qbe-go ./cmd/qbe-go
```

Optionally install it on your `PATH`:

```sh
go install ./cmd/qbe-go
```

### Compile and link a function

Create `add.ssa`:

```qbe
export function w $add(w %a, w %b) {
@start
	%c =w add %a, %b
	ret %c
}
```

Compile it to assembly:

```sh
./qbe-go -o add.s add.ssa
```

Create a small C driver:

```c
#include <stdio.h>

extern int add(int, int);

int main(void) {
	printf("%d\n", add(2, 3));
	return 0;
}
```

Assemble, link, and run:

```sh
cc driver.c add.s -o add
./add
# 5
```

On `arm64_apple`, the exported QBE symbol `$add` becomes the Mach-O symbol
`_add`. A representative generated assembly file looks like this:

```asm
.text
.globl _add
.p2align 2
_add:
	stp x29, x30, [sp, #-16]!
	mov x29, sp
Ladd_0:	// @start
	mov w8, w0
	mov w9, w1
	add w0, w8, w9
	mov sp, x29
	ldp x29, x30, [sp], #16
	ret
```

### One-command demo

```sh
go run ./cmd/qbe-dev example
```

This builds the compiler, compiles `examples/hello.ssa`, assembles and links it
with `cc`, and runs the resulting program:

```text
Hello from QBE-Go!
```

### Run the tests

```sh
# Compile and assemble the supported corpus. Generated binaries are not run.
go test ./...

# Execute the runtime subset with a timeout and resource limits.
QBE_RUNTIME=1 go test ./test -run TestOriginalRuntime -v

# Compile-time benchmarks.
go test ./bench -bench . -benchmem
```

See [Testing](#testing) for the safety model and corpus details.

---

## CLI Reference

```text
qbe-go [options] <input.ssa | ->
```

| Flag | Default | Description |
|---|---|---|
| `-o` | standard output | Write assembly to a file; use `-` for stdout. File output is written atomically after a successful compile. |
| `-t` | host target | Select the target backend: `arm64_apple`, `arm64`, or `amd64` (`amd64_sysv` is an alias). Use `-t ?` or `-targets` to list them. |
| `-O0` | off | Disable the optimization pipeline. |
| `-O1` | on | Enable optimizations (the default). |
| `-g` | off | Emit `.file`/`.loc` source line directives for DWARF line tables. |
| `-dump-ir` | off | Dump IR after each pipeline stage to stderr. |
| `-targets` | off | List available targets and exit. |
| `-version` | off | Print the build version and exit. |
| positional argument | required | Input `.ssa` file, or `-` to read stdin. |

The default target is `arm64_apple` on macOS arm64, `arm64` on Linux arm64,
and `amd64` on Linux x86_64.

Examples:

```sh
# Write assembly to stdout.
./qbe-go input.ssa > out.s

# Read stdin and write stdout.
cat input.ssa | ./qbe-go -t amd64 -o - -

# Write to a file.
./qbe-go -o out.s input.ssa

# Disable optimizations.
./qbe-go -O0 -o out.s input.ssa

# Explicitly select the Apple ARM64 backend.
./qbe-go -t arm64_apple -o out.s input.ssa

# Emit ELF/AAPCS64 assembly for Linux ARM64.
./qbe-go -t arm64 -o out.s input.ssa

# Emit System V assembly for Linux x86_64.
./qbe-go -t amd64 -o out.s input.ssa
```

Flags must appear before the input path, following Go's standard `flag`
package behavior. Parsing and compile errors return exit code 2 and 1,
respectively. A failed compile leaves an existing `-o` file untouched.

### How output is organized

For each input file, QBE-Go emits:

1. Global data definitions first, because code references symbols by name.
2. One assembly section per function.
3. Function labels, block labels, instructions, and comments identifying the
   original QBE block.

The generated file is ordinary ARM64 assembly and can be assembled by the
platform toolchain. Apple mode uses Mach-O conventions; Linux `arm64` mode uses
ELF sections, symbol metadata, and AAPCS64 conventions.

---

## Compilation Pipeline

The CLI runs the following pipeline for every function:

```text
                .ssa text
                    │
                 parser
                    │
              ir.Function
                    │
     analysis.Prepare(f)       (parser input, already SSA)
     analysis.SSA(f)           (builder input, construct SSA)
                    │
            target.Simplify    (ARM64 peepholes + address folding)
                    │
                opt.SCCP    (constant propagation)
                    │
                opt.GVN    (pure expressions + available loads)
                    │
             opt.MemoryOpt (store forwarding + DSE)
                    │
                opt.DCE
                    │
              opt.CopyProp     (before phi elimination)
                    │
              opt.PhiElim
                    │
        codegen.Spill(f, target)
                    │
             target.ABI0(f)    (AAPCS64 lowering)
                    │
   codegen.NewRegAllocator(...).Allocate()
                    │
         target.Emit(f, globals)
                    │
                  .s file
```

The CLI is a thin wrapper around `pipeline.CompileSSA`. The same `pipeline`
package is used by the test harness, benchmarks, and language frontends, so
there is only one implementation of the pass order and lowering contract.

### Stage responsibilities

| Stage | What it does |
|---|---|
| `parser` | Parses QBE text into functions, data objects, types, blocks, phis, and instructions. Parse errors are recoverable through `Parser.Err()`. |
| `analysis.Prepare` | Rebuilds CFG predecessors, RPO, dominators, dominance frontiers, liveness, and use/def information for already-SSA parser input. It does not rename temporaries. |
| `analysis.SSA` | Constructs SSA for builder-created or other non-SSA IR: inserts phis, renames temporaries, and recomputes liveness. |
| `opt.SplitBlockLocalDefs` | Gives repeated block-local definitions fresh names so later memory passes can treat them as SSA. |
| `target.Simplify` | Target-specific peepholes, including `madd`/`msub` fusion, integer identities, and folding `add base, constant` into a single load/store offset. |
| `opt.SCCP` | Sparse constant propagation, constant branch folding, and unreachable-block removal. |
| `opt.LowerBlits` | Expands small constant-size, non-overlapping `blit`s into loads/stores. |
| `opt.FoldConstantMemory` | Propagates known bytes through non-escaping local allocations and folds covered loads. |
| `opt.GVN` | Scoped value numbering over the dominator tree for pure expressions, plus available-load dataflow across CFG joins using conservative alias roots. |
| `opt.MemoryOpt` | Store-to-load forwarding and dead-store elimination with parameter and local-allocation alias classes. |
| `opt.PromoteAllocs` | Replaces non-escaping scalar/field allocations with SSA values and removes dead local stores. |
| `opt.DCE` | Iterative dead-code elimination for pure, unused results. |
| `opt.CopyProp` | Collapses single-definition copy chains and redundant phis. It runs before `PhiElim`. |
| `opt.PhiElim` | Replaces phi nodes with parallel copies on CFG edges, creating critical-edge blocks when necessary. |
| `codegen.Spill` | Rewrites high-pressure temporaries to frame slots using loop-depth-aware costs. |
| `target.ABI0` | Lowers parameters, calls, returns, aggregates, variadics, `env`, and TLS to the target calling convention. |
| `codegen.RegAllocator` | Builds a global interference graph, coalesces copy-related live ranges, and colors temporaries into physical registers. |
| `opt.SimplifyCFG` | Removes empty jump blocks and merges fallthrough blocks after allocation, improving branch layout. |
| `target.Emit` | Emits ARM64 instructions, frame prologue/epilogue, data, and symbol references. |

### Pipeline contract

The order matters:

- Use `analysis.Prepare` for parsed `.ssa` input, because it already has explicit
  SSA values and phis.
- Use `analysis.SSA` for IR built manually through `builder.Builder`.
- Non-SSA input first gets block-local repeated definitions split into fresh
  names. Phi-free input that still has cross-block redefinitions is converted
  with full SSA construction. Input that already contains phis keeps the
  partial path and skips the SSA-dependent memory passes.
- Blit lowering and constant-memory folding run before GVN so the resulting
  loads/stores can participate in normal value numbering.
- Run `CopyProp` **before** `PhiElim`; phi elimination creates parallel copies
  whose semantics a global copy map cannot safely rewrite. `PhiElim` itself
  emits direct copies for independent sources and snapshots only for swaps or
  cycles.
- Run `Spill` before `ABI0`, because spilling rewrites high-level temporaries.
- Run `ABI0` before register allocation, because ABI lowering introduces
  physical-register moves and frame locations. The allocator models those
  physical registers as precolored live ranges.
- The pipeline verifies structural IR after every stage and runs the stricter
  SSA checks at preparation, allocation promotion, and before lowering. Set
  `pipeline.Options{DisableVerification: true}` only when profiling the
  compiler itself.

If you embed QBE-Go, keep this order unless you have a specific reason to
replace a stage.

---

## Supported QBE Subset

QBE-Go implements the subset exercised by the included upstream tests and the
Apple ARM64 ABI. The main supported areas are:

| Area | Support |
|---|---|
| **Top level** | `function`, `export function`, `data`, `export data`, `thread data`, type definitions. |
| **Functions** | Scalar returns (`w`, `l`, `s`, `d`), void functions, aggregate returns via a hidden pointer, and variadic definitions. |
| **Control flow** | Basic blocks, fallthrough parsing, unconditional and conditional jumps, explicit `phi` nodes. |
| **Values** | Temporaries, integer and floating constants, symbols, `undef`, frame-relative values. |
| **Arithmetic** | `add`, `sub`, `mul`, `div`, `udiv`, `rem`, `urem`, `neg`; integer bitwise and shifts. |
| **Comparisons** | Word/long signed and unsigned comparisons; float/double comparisons including unordered forms. |
| **Memory** | `load`, `store`, byte/half/word/long/float/double widths, signed/unsigned narrow loads, `blit`. |
| **Conversions** | Integer extensions, `exts`, `truncd`, integer/float conversions, `cast`. |
| **Allocation** | `alloc4`, `alloc8`, `alloc16`, including dynamic-size stack allocation. |
| **Calls** | Scalar and typed calls, more than eight arguments, stack arguments, aggregate arguments/results. |
| **Aggregates** | Nested types, arrays, alignment, data fields, small GPR/FPR passing, HFAs, large values by reference, `sret`. |
| **Variadics** | Variadic calls and definitions; `vastart`/`vaarg` using Apple's stack-based `va_list` and the standard AAPCS64 register/stack `va_list`. |
| **Environment** | QBE `env` parameters and call arguments through `x9`. |
| **TLS** | `thread data`, `thread $sym`, Mach-O TLS descriptors, and ELF initial-exec TLS. |

The included tests are the authoritative compatibility check for the current
subset. Features outside the table may parse but are not necessarily lowered
correctly.

### Known exclusions

- `test/dark.ssa` is excluded because upstream QBE itself skips it on
  `arm64_apple`.
- `test/queen.ssa` is compile-only because its runtime exceeds the default
  safety budget.
- Files beginning with `_` are upstream developer/scratch tests and are not part
  of the harness.
- Linux ARM64 now runs the upstream corpus and the semantic, differential,
  ABI, regalloc, and frontend integration suites. macOS remains the primary,
  most battle-tested target.
- Linux x86_64 has a scalar System V spike; other non-ARM64 targets are not
  implemented.

---

## The IR in 30 Seconds

QBE IR is a typed, three-address SSA language. Here is a simple function:

```qbe
export function w $add(w %a, w %b) {
@start
	%c =w add %a, %b
	ret %c
}
```

Key conventions:

- `$name` — global symbol (function or data).
- `%name` — temporary value.
- `@name` — basic block label.
- `w`, `l`, `s`, `d` — value classes: 32-bit integer, 64-bit integer,
  32-bit float, 64-bit double.
- `:type` — aggregate type reference in parameters and returns.
- `phi` — explicit SSA merge point.

A loop with phis looks like this:

```qbe
export function w $sum(w %n) {
@start
	jmp @loop
@loop
	%i =w phi @start 0, @body %i1
	%s =w phi @start 0, @body %s1
	%c =w csltw %i, %n
	jnz %c, @body, @done
@body
	%s1 =w add %s, %i
	%i1 =w add %i, 1
	jmp @loop
@done
	ret %s
}
```

Every instruction carries up to three operands. Unused operands are `undef`;
the IR must not confuse `undef` with the constant zero.

---

## Library Usage

QBE-Go exposes its pipeline as ordinary Go packages. You can use the parser and
backend directly, or construct IR programmatically with the builder.

### Compile parsed `.ssa` input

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
	if err := os.WriteFile("out.s", asm, 0644); err != nil {
		log.Fatal(err)
	}
}
```

### Build IR with the builder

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

### Embedding notes

- Set `target.Out` before emitting anything.
- Emit data before functions if the generated code references global symbols.
- `Emit` returns an error for unsupported opcodes instead of silently producing
  wrong assembly.
- If you add a pass that changes blocks, phis, or liveness, recompute the
  relevant analyses before the next stage.

---

## ARM64 and Apple ABI

The `arm64_apple` target implements the Apple ARM64 calling convention used by
macOS, and `arm64` implements the Linux ELF/AAPCS64 convention. Both cover the
scalar, aggregate, variadic, and TLS details needed for C interoperability.

### Scalars

- Integer and pointer arguments use `x0`–`x7`, then stack slots.
- Floating-point arguments use `v0`–`v7`, then stack slots.
- Scalar returns use `x0` for integers and `v0` for floats/doubles.
- Stack arguments follow AAPCS64 alignment and slot rules.

### Aggregates

- Small aggregates are classified and passed in GPRs.
- Homogeneous floating-point aggregates (HFAs) are passed in FPRs.
- Large aggregates are passed by reference.
- Large aggregate returns use the `sret` pointer in `x8`.
- Aggregates that overflow the register budget are passed on the stack.
- By-value aggregate parameters and arguments may use frame blobs so the
  callee receives a stable address.

### Debug line information

The CLI can attach source line directives to generated assembly:

```sh
./qbe-go -g -o out.s input.ssa
```

This emits `.file`/`.loc` directives and lets the platform assembler produce a
DWARF line table. The line table maps original `.ssa` instructions to generated
instructions; instructions introduced by lowering have no source line.

For pipeline debugging, use `-dump-ir` to print the QBE-like IR after every
stage to stderr:

```sh
./qbe-go -dump-ir -o out.s input.ssa 2> pipeline.ir
```

### ABI conformance tests

In addition to the upstream ABI corpus, `test/abi/` contains generated calls
for ten integer arguments, mixed integer/floating arguments, and mixed
register/stack arguments. These tests caught and now guard against register
liveness bugs around ABI parameter copies.

### Apple-specific details

- Mach-O symbol names receive the `_` prefix in `arm64_apple` mode.
- Symbol addresses use `@PAGE`/`@PAGEOFF` where appropriate.
- Variadic calls and definitions follow Apple's stack-based `va_list`
  convention; `vastart` and `vaarg` are lowered accordingly.
- QBE `env` parameters and arguments use `x9`.
- Thread-local symbols use Mach-O TLS descriptors and `__tlv_bootstrap`.
- Dynamic `alloc` adjusts `sp` with 16-byte alignment.

The test corpus includes C drivers for ABI tests, so the calling convention is
validated against code compiled by the platform C compiler (clang on macOS),
not only against QBE-Go's own output.

---

## Code Generation

### Spilling

Before register allocation, `codegen.Spill` rewrites values that exceed the
target's safe register budget into frame slots.

- Spill choices use loop depth and use/def cost, so hot loop values are kept in
  registers where possible.
- Spill slots are reused when live ranges do not interfere, reducing frame
  size.
- Reloads are cached within a block until a call or redefinition, avoiding
  repeated loads of the same slot.
- Values live across calls or TLS lookups stay in callee-saved registers when
  they fit. Only the excess over the 10-GPR / 8-FPR callee-saved budget is
  spilled.
- The allocator's safe limits are currently **22 GPRs** and **28 FPRs**.
- Boundary pressure compares `In` and `Out` separately instead of summing
  them. Loop headers often have disjoint loop-carried inputs and next values,
  and the instruction-level limit still catches real peaks inside a block.
- Spill code handles large frame offsets, jump arguments, and pressure at block
  boundaries.

### Register allocation

`codegen.RegAllocator` is a global interference-graph allocator:

- Liveness is computed over the whole CFG, so a value has one color for its
  complete live range instead of a block-local hint per boundary.
- Copy-related temporaries are coalesced before coloring when their live ranges
  do not interfere. This removes ABI move chains, snapshot copies, and
  loop-carried copies without consuming extra registers.
- Fixed ABI registers are modeled as precolored live ranges. Physical liveness
  covers incoming parameter registers, call argument registers up to the call,
  return registers, and TLS clobbering.
- Values live across calls or TLS lookups are restricted to callee-saved
  registers.
- Groups are colored with a DSATUR-style heuristic. Copy preferences and
  caller-saved registers are preferred when they are legal, reducing
  callee-save prologue/epilogue traffic.
- Self-copies left after coloring are removed. Callee-saved usage is collected
  from the rewritten IR so only registers that actually appear are saved.

### Emission

`arch/arm64` emits:

- Function prologues and epilogues with `x29`/`x30` frame handling.
- Block labels and comments identifying the original QBE block.
- ARM64 arithmetic, branches, loads/stores, calls, and aggregate moves.
- Mach-O and ELF global data and symbol references.
- Mach-O TLS descriptors and ELF initial-exec TLS sequences.

The emitter is deliberately conservative: unsupported opcodes produce an error
instead of a partially correct instruction sequence.

---

## Optimization Passes

The default pipeline is designed around correctness first, then code size.

| Pass | Default? | Purpose |
|---|---|---|
| `opt.SplitBlockLocalDefs` | Yes | Normalize block-local repeated definitions so SSA-only memory passes can run on common non-SSA input. |
| `target.Simplify` | Yes | ARM64 peepholes, including `madd`/`msub` fusion and address folding. |
| `opt.LowerBlits` | Yes | Expand small constant-size, non-overlapping `blit`s into load/store pairs. |
| `opt.FoldConstantMemory` | Yes | Track known bytes in non-escaping local allocations and fold covered loads to constants. |
| `opt.GVN` | Yes | Value numbering over the dominator tree for pure expressions, plus cross-block available-load CSE with alias classes. |
| `opt.MemoryOpt` | Yes | Store-to-load forwarding and dead-store elimination with parameter and local-allocation alias classes. |
| `opt.PromoteAllocs` | Yes | Replace non-escaping allocations with SSA values; remove dead local stores. |
| `opt.DCE` | Yes | Remove pure instructions whose results are unused. |
| `opt.CopyProp` | Yes | Collapse single-definition copy chains and redundant phis. Must run before `PhiElim`. |
| `opt.PhiElim` | Yes | Replaces phis with copies on CFG edges, using direct copies for independent sources and snapshots for swaps/cycles. Self-assignments are dropped. |
| `opt.SCCP` | Yes | Sparse constant propagation for integer operations, copies, and comparisons, plus constant branch folding and unreachable-block removal. |
| `opt.Fold` | Helper | Constant-folding helpers used by optimization code. |

### Why the optimizer is conservative

QBE-Go does not yet have a full points-to analysis. As a result:

- Load/store forwarding is a must-analysis over exact roots. Pointer
  parameters are may-alias with each other and non-local roots; distinct local
  allocations, frame locations, and symbols are disjoint.
- Calls, `blit`, and TLS access still clobber all remembered memory facts.
- Copy propagation only substitutes values with a single definition (or
  constants), so cross-block non-SSA input remains correct.
- Copy propagation runs before phi elimination, where parallel-copy semantics
  are not yet present.

These restrictions favor correctness and predictable code generation over
aggressive optimization. They are intentional extension points, not hidden
assumptions.

### Representative code-size wins

As of v0.6.0, emitted assembly sizes on the test workloads compare as follows:

| Workload | v0.5.0 | v0.6.0 |
|---|---:|---:|
| `sum` | 20 ins / 403 B | 19 ins / 388 B |
| `mandel` | 88 ins / 1885 B | 84 ins / 1767 B |
| `collatz` | 54 ins / 1155 B | 50 ins / 1059 B |
| `spill1` | 82 ins / 1418 B | 81 ins / 1391 B |
| `tls` | 202 ins / 3981 B | 202 ins / 3981 B |
| `strspn` | 32 ins / 825 B | 29 ins / 675 B |
| `load2` | 20 ins / 382 B | 20 ins / 382 B |
| `load3` | 31 ins / 653 B | 28 ins / 579 B |
| `ldbits` | 21 ins / 558 B | 21 ins / 442 B |
| `ifc` | 100 ins / 2814 B | 87 ins / 2423 B |
| `queen` | 237 ins / 4556 B | 229 ins / 4361 B |
| `vararg2` | 671 ins / 13417 B | 639 ins / 13042 B |

`strspn` loses its entire fixed frame after allocation promotion, `load2`/`load3`
collapse their blits and then propagate the copied bytes, and `spill1` keeps all
17 loop values in registers with no stack spills. The latest reductions also
remove empty CFG scaffolding, preserve fewer call-live values in callee-saved
registers, and use immediate/swapped compare operands. The remaining gains come
from global coalescing, GVN, address folding, copy propagation, and
`madd`/`msub` fusion.

---

## Testing

The test corpus in `test/` is adapted from the upstream QBE test suite. It is
split into two curated lists in `test/qbe_test.go`.

### Default tests: compile and assemble only

```sh
go test ./...
```

- Runs **58 selected tests** through the same pipeline as the CLI.
- Writes each generated assembly file to a temporary directory.
- Assembles it with `cc -c` and a 20-second timeout.
- **Never executes the resulting binary.**

This is the safe default for CI and local development. If no C compiler is
available, the tests that need `cc` are skipped. CI runs the suite natively on
both `macos-15` and `ubuntu-24.04-arm`; the semantic, differential, ABI,
regalloc, and frontend packages also run on both ARM64 hosts.

### Runtime tests: opt-in and limited

```sh
QBE_RUNTIME=1 go test ./test -run TestOriginalRuntime -v
```

- Runs **57 generated binaries**.
- Each program has a 3-second context timeout.
- A shell-level CPU limit and file-size limit act as hard backstops.
- Output is capped at 256 KiB so a runaway program cannot exhaust memory.
- Expected output and C driver code are extracted from the upstream
  `>>> output` / `>>> driver` comment sections.

### cproc integration

`test/cproc/` compiles C with [cproc], feeds the generated QBE IR through
QBE-Go, then assembles, links, and runs the result. It is an opt-in external
integration suite because cproc is a separate C compiler:

```sh
CPROC=/path/to/cproc/cproc CPROC_SOURCE=/path/to/cproc \
  go test -count=1 ./test/cproc -v
```

`cproc-qbe` must be next to the `cproc` binary. `CPROC_SOURCE` is optional and
adds cproc's golden `.qbe` outputs to the compile-only corpus. CI builds the
pinned cproc commit and runs the suite on both Linux x86_64 and Linux ARM64. The
runtime suite covers arithmetic, control flow, structs, bitfields, floats,
varargs, function pointers, VLAs, TLS, global initializers, and libc string
calls.

[cproc]: https://github.com/michaelforney/cproc

### Hare integration

`test/harec/` uses the real Hare compiler frontend. `harec` emits QBE IL for
functions, loops, globals, and sub-word return types; QBE-Go compiles it, a C
driver links against it, and the result runs.

```sh
HAREC=/path/to/harec/.bin/harec go test -count=1 ./test/harec -v
```

The complete Hare test suite is also runnable against the QBE-Go CLI:

```sh
go build -o /tmp/qbe-go ./cmd/qbe-go
make -C /path/to/harec check QBE=/tmp/qbe-go
```

CI builds a pinned harec revision and runs both the focused integration test and
the full 39-test Hare suite on Linux AMD64 and Linux ARM64.

### Semantic, differential, and pressure tests

The runtime suite also includes generated tests under `test/`:

- `test/semantic` generates 36 deterministic programs with a known expected
  exit code. It covers arithmetic expressions, loops with phis, branches,
  memory loads/stores, allocation-backed loop counters, blits, branch phis, and
  pointer arguments passed to helper functions.
- `test/differential` compiles the same generated programs twice: once with the
  full optimizer and once with optimizations disabled, then compares both
  results.
- `test/regalloc` generates high-register-pressure programs around and above
  the 22-GPR limit, with and without call-live values.
- `test/abi` exercises ten-argument calls and mixed integer/floating/stack
  argument placement.

The default `go test ./...` compiles and assembles these cases. Execution is
opt-in like the upstream runtime corpus:

```sh
QBE_RUNTIME=1 go test ./test/semantic ./test/differential ./test/regalloc ./test/abi -v
```

### Corpus notes

- `dark.ssa` is excluded because upstream QBE skips it on `arm64_apple`.
- `queen.ssa` is compiled and assembled but excluded from runtime because it is
  too slow for the default budget.
- Files starting with `_` are upstream scratch/developer tests and are not part
  of the harness.
- The aggregate and memory tests (`abi1`–`abi9`, `mem1`–`mem3`) also validate
  interoperability with C drivers compiled by the platform C compiler.

### Run a single test

```sh
go test ./test -run 'TestOriginalCompile/abi1.ssa' -v
QBE_RUNTIME=1 go test ./test -run 'TestOriginalRuntime/abi1.ssa' -v
```

### Fuzzing

The parser and the full SSA-to-assembly pipeline have fuzz targets. Normal
`go test ./...` runs their seed corpus; active fuzzing is opt-in:

```sh
go test ./parser -run '^$' -fuzz '^FuzzParse$' -fuzztime=30s
go test ./pipeline -run '^$' -fuzz '^FuzzCompileSSA$' -fuzztime=30s
```

The pipeline target covers parsing, SSA analyses, optimization, spilling, ABI
lowering, register allocation, and emission. Its seed corpus now includes
allocation-backed loops, constant blits, pointer-call memory access, and both
parser and full-pipeline coverage of these shapes. Generated crash corpora are kept
under the package's `testdata/fuzz/` directory and become regression tests. A
separate nightly workflow runs five-minute fuzz sessions for both targets.

### Test-only language frontends

`test/frontends/` contains small language frontends that emit QBE SSA and push
it through the same backend pipeline as the CLI. They are intentionally kept
under `test/` rather than exposed as production commands.

The Brainfuck frontend is the reference implementation. It covers loops, phis,
memory access, libc I/O, and nested control flow, with examples for hello
world, cat, counters, reverse input, clearing, and 8-bit wrap. It also includes
a `bfc` command for terminal use:

```sh
go build -o /tmp/bfc ./test/frontends/bf/cmd/bfc
/tmp/bfc -o hello.s hello.bf
cc hello.s -o hello
./hello
```

Use `bfc -S` to emit QBE SSA instead of assembly. See
[`test/frontends/README.md`](test/frontends/README.md) for the frontend API and
instructions for adding another language.

```sh
go test ./test/frontends/...
QBE_RUNTIME=1 go test ./test/frontends -run TestFrontendRuntime -v
```

### Coverage

Coverage is collected in CI for the platform-independent test suite:

```sh
go test -count=1 -covermode=atomic -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
```

The CI workflow uploads `coverage.out` as an artifact.

### Releases

The current release is **v0.13.0**. Tagging a commit with `v*` triggers
`.github/workflows/release.yml`. The workflow builds versioned `darwin/arm64`,
`linux/arm64`, and `linux/amd64` archives, generates a combined `SHA256SUMS`,
and publishes the assets to the GitHub release. Release builds inject the tag
into `qbe-go -version` with linker flags.

### Continuous integration

The workflow in `.github/workflows/ci.yml` runs on pull requests and manual
dispatch, not on post-merge `main` pushes. Main uses a ruleset that requires a
pull request and all five checks before merge:

- **macOS arm64:** trusted same-repository PRs (`OWNER`, `MEMBER`, or
  `COLLABORATOR`) run on a self-hosted Apple-silicon runner; fork and bot PRs
  fall back to GitHub-hosted macOS. The job runs formatting, `go vet`, the full
  compile/assemble suite, a benchmark smoke run, and the opt-in runtime suites.
  The self-hosted runner still runs as the host user; use a dedicated user or
  VM if stronger isolation is required.
- **Linux build:** `go vet`, the platform-independent suite, AMD64 compile/
  assemble tests, cproc integration, and the full Hare suite, plus the opt-in
  upstream runtime corpus on x86_64.
- **Linux arm64:** the upstream corpus plus semantic, differential, ABI,
  regalloc, frontend, cproc integration, the full Hare suite, and runtime suites
  on native ARM64 hardware.
- **Fuzz smoke:** short parser and pipeline fuzzing runs against both Mach-O
  and ELF emission.
- **Coverage:** generates and uploads the coverage profile.

No secrets are required. The cproc and harec jobs download pinned public source
archives and build them with the host C compiler. The same checks are available
through the developer CLI:

```sh
go vet ./...
go run ./cmd/qbe-dev test
go run ./cmd/qbe-dev test -runtime
```

`qbe-dev test` runs the unit/compile suite; `-runtime` adds the opt-in
execution suite. The raw `go test` commands remain available for focused runs.

### Benchmarks

```sh
go test ./bench -bench . -benchmem
```

The developer CLI builds QBE-Go once and compares it with a C QBE binary.
Object sizes are read directly from ELF/Mach-O objects with Go's `debug`
packages; no external `size`, `awk`, or Python helpers are needed.

```sh
go run ./cmd/qbe-dev bench size -qbe /opt/homebrew/bin/qbe
go run ./cmd/qbe-dev bench time -qbe /opt/homebrew/bin/qbe
go run ./cmd/qbe-dev bench runtime -qbe /opt/homebrew/bin/qbe
```

- `bench size` reports decimal `.text` sizes for every non-underscore test;
  `-underscore` includes the `_chacha20`/`_gcm2` stress cases.
- `bench time` reports median wall time and compile work after subtracting
  the empty-function startup floor.
- `bench runtime` compiles selected workloads with both backends, links them
  with `cc`, checks output parity, and reports median child-process CPU time.
- `bench corpus` reports compile/assemble parity for the full corpus.
- `bench all` runs all four comparisons.

Run `go run ./cmd/qbe-dev bench <command> -h` for flags such as `-iters`,
`-target`, `-qbe-go`, and `-cc`.

---

## Benchmarks

The `bench/` package measures the parser and the full compile pipeline on
representative inputs. Results are machine- and toolchain-dependent; the values
below are from an Apple M1 development machine running Go 1.27.4.

| Benchmark | Time | Memory | Allocations |
|---|---:|---:|---:|
| `BenchmarkParseMandel` | ≈ 21.3 µs/op | 32.2 KB/op | 149 allocs/op |
| `BenchmarkCompileMandel` | ≈ 100 µs/op | 100 KB/op | 1,001 allocs/op |
| `BenchmarkCompileSpill1` | ≈ 105 µs/op | 97.5 KB/op | 924 allocs/op |
| `BenchmarkCompileGVNLoop` | ≈ 24.0 µs/op | 34.2 KB/op | 281 allocs/op |

The benchmark workloads cover:

- `mandel` — a mixed real-world computation.
- `spill1` — high register pressure and spilling.
- `gvnloop` — redundant arithmetic inside a loop.
- Additional local workloads used during performance work: `sum`, `fib`, and
  `collatz`.

The benchmark pipeline matches the CLI exactly:

```text
Prepare -> SplitBlockLocalDefs -> Simplify -> SCCP -> LowerBlits
        -> FoldConstantMemory -> SCCP -> GVN -> MemoryOpt -> PromoteAllocs
        -> DCE -> CopyProp -> PhiElim -> Spill -> ABI0
        -> RegAlloc -> SimplifyCFG -> Emit
```

---

## Performance Notes

The backend currently favors compact, predictable code:

- **Global register allocation.** Interference graph coloring with copy
  coalescing, global liveness, and precolored ABI registers.
- **Call-live allocation.** A small callee-saved budget keeps the hottest
  call-live values in registers while the rest are spill-costed.
- **Loop-aware spilling.** Spill costs include loop depth and use/def
  information; the safe limits are 22 GPRs / 28 FPRs.
- **Stack-slot promotion.** Non-escaping scalar and field allocations become
  SSA values; store-only allocations are removed.
- **Alias-aware memory optimization.** Parameter roots, local-allocation
  escape analysis, offset-sensitive invalidation, and constant-byte folding.
- **Blit lowering.** Small non-overlapping blits become load/store pairs before
  GVN and memory folding.
- **CFG cleanup.** After register allocation has removed self-copies, empty
  jump blocks and redundant single-predecessor blocks are removed.
- **Compare lowering.** Integer compares use immediate operands and swap
  constant-left operands with the inverse condition.
- **Address folding and instruction fusion.** `add base, constant` becomes an
  addressing mode, and ARM64 `madd`/`msub` patterns replace separate
  multiply/add sequences where legal.
- **Branch cleanup.** Fallthrough branches are elided and fused conditional
  branches use inverted conditions where appropriate.

Compile time remains lightweight on normal SSA input: `BenchmarkCompileMandel`
is approximately 0.5 ms/op on the M1 development machine, including verification
and optimization. `BenchmarkCompileBFMandel` is about 52 ms/op, now close to
C QBE's ~38 ms rather than the earlier 2x gap. The verifier combines structural
and SSA checks, analyses reuse their storage across rebuilds, and register
allocation only builds a graph for temporaries that actually occur in the IR.

---

## Repository Layout

| Path | Responsibility |
|---|---|
| `cmd/qbe-go/` | Production CLI and target selection. |
| `cmd/qbe-dev/` | Unified developer CLI: test, bench, example. |
| `internal/devtool/` | Developer CLI implementation and workload helpers. |
| `pipeline/` | Shared parse, optimize, lower, and emit orchestration. |
| `ir/` | IR definitions: functions, blocks, instructions, refs, types, data. |
| `builder/` | Fluent API for constructing IR. |
| `parser/` | QBE `.ssa` lexer and parser. |
| `analysis/` | CFG, RPO, dominators, dominance frontiers, liveness, loop depth, SSA construction, verification. |
| `opt/` | SCCP, GVN, DCE, copy propagation, phi elimination, and constant folding. |
| `codegen/` | Spilling and register allocation. |
| `arch/` | Target interface and architecture implementations. |
| `arch/arm64/` | ARM64 lowering, AAPCS64 ABI, peepholes, and assembly emission. |
| `arch/amd64/` | Linux/System V AMD64 target. |
| `test/` | Upstream-derived `.ssa` corpus and safe test harness. |
| `test/cproc/` | Optional cproc-to-QBE integration suite. |
| `test/harec/` | Optional Hare-to-QBE integration suite. |
| `test/harness/` | Shared compile/assemble/run support for integration tests. |
| `test/semantic/` | Deterministic random programs with an expected-result oracle. |
| `test/differential/` | Optimized vs lowering-only pipeline comparisons. |
| `test/regalloc/` | High-register-pressure programs and spill tests. |
| `test/abi/` | Generated register/stack/mixed-class ABI conformance tests. |
| `test/frontends/` | Test-only language frontends and their shared harness. |
| `examples/` | Small demo inputs such as the one-command hello program. |
| `bench/` | Compile-time benchmarks. |
| `util/` | Small shared utilities, including bitsets. |

### Package map

```text
ir  (core data model)
 ├── builder
 ├── parser
 ├── analysis
 ├── opt
 ├── codegen
 └── arch
       └── arch/arm64

pipeline  (shared pass order)
 ├── parser
 ├── analysis
 ├── opt
 ├── codegen
 └── arch
```

Most packages build on the core `ir` types. `pipeline` is the shared
orchestration layer used by the CLI, tests, benchmarks, and frontends. Library
users can replace any stage while keeping the rest of the pipeline intact.

---

## Limitations and Roadmap

### Current limitations

- **Linux ARM64 is newly validated.** macOS remains the primary, most
  battle-tested target. Linux coverage focuses on the curated QBE corpus and
  PIE/shared-library smoke tests; distro/toolchain combinations are narrower.
- **AMD64 platform scope.** It is Linux/System V only. Initial-exec TLS is
  supported for executables and startup-loaded shared libraries; general-
  dynamic TLS/dlopen, the Windows ABI, and broader PIE/shared-library toolchain
  combinations are not covered.
- **Conservative alias roots.** GVN is offset- and width-sensitive within a
  root, but does not yet have full points-to analysis. Store forwarding and DSE
  are block-local.
- **SCCP is conservative.** It folds constants, copies, and constant branches;
  more aggressive conditional propagation remains future work.
- **Not all of QBE is implemented.** The supported subset is defined by the
  parser, backend, and test corpus; unsupported features may fail to parse or
  lower.
- **Runtime tests are opt-in.** This is a safety decision: generated code is not
  executed during ordinary `go test ./...`.

### Possible next steps

- Broader ARM64 coverage: more libc/toolchain combinations, cross-distro CI,
  and additional shared-library edge cases.
- Full points-to analysis and cross-block store forwarding/dead-store
  elimination.
- More aggressive conditional constant propagation and loop optimizations.
- Further register-allocation and copy-coalescing tuning.
- AMD64: general-dynamic TLS/dlopen, Windows ABI, and broader PIE/shared-
  library toolchain coverage.
- More upstream QBE tests and cross-target CI.

---

## Development Workflow

### Common commands

```sh
# Format
gofmt -w .

# Static checks
go vet ./...

# Safe compile/assemble suite
go test -count=1 ./...

# Opt-in runtime suite
QBE_RUNTIME=1 go test -count=1 ./test -run TestOriginalRuntime -timeout 300s

# Benchmarks
go test ./bench -bench . -benchmem -count=3
```

### Adding or changing a feature

1. Add a focused parser or IR test.
2. Add an optimization unit test if the change touches `opt/`.
3. Add a compile test and, for code that executes, a runtime driver section.
4. Run the full default suite and the opt-in runtime suite for backend/ABI
   changes.
5. Keep generated assembly comments and diagnostics useful; they are part of
   the debugging experience.

### Debugging generated code

- Use `-o out.s` and inspect block labels/comments in the emitted assembly.
- Compare the same `.ssa` input at different pipeline stages with a small Go
  harness if an optimization is suspected.
- For ABI issues, build the generated `.s` with a C driver using `cc -g`.
- For register-pressure bugs, start with `test/spill1.ssa`; it exercises a
  deliberately high-pressure loop.

---

## Comparison with C QBE

| Feature | Original QBE (C) | QBE-Go |
|---|---|---|
| Implementation language | C99 | Go |
| Input | `.ssa` text | `.ssa` text + Builder API |
| Output targets | AMD64, ARM64, RISC-V | ARM64 Apple/Linux; Linux AMD64 (System V) |
| Dependencies | libc | Go standard library |
| Aggregate ABI | Full | AAPCS64 aggregates/HFAs; SysV AMD64 register and memory aggregates, `sret` |
| Variadic functions | Full | ARM64 and SysV AMD64 calls/definitions (`vastart`/`vaarg`) |
| TLS / env | Available | ARM64 Mach-O/ELF TLS; AMD64 initial-exec TLS; QBE `env` |
| Runtime test harness | Upstream suite | Curated, opt-in, resource-limited harness |
| Primary goal | Production compiler backend | Readable, hackable Go backend |

QBE-Go is not a drop-in replacement for every QBE feature. It is a focused,
independently implemented backend that follows QBE's IR design and validates
itself against a substantial portion of the upstream test corpus. For the
supported targets it also implements QBE 1.3 section/common linkage,
`dbgfile`/`dbgloc` debug directives, and sub-word ABI classes.

On the representative `arm64_apple` workloads, object `__TEXT` sizes match or
beat C QBE on all 12 samples: `mandel` is 332 B vs 352 B, `collatz` 188 B vs
236 B, `spill1` 256 B vs 296 B, `tls` 648 B vs 728 B, `load2` 80 B vs 188 B,
and `vararg2` 2,236 B vs 2,596 B. `sum`, `strspn`, `ldbits`, and `queen` match
or improve as well.

On Linux ARM64, ELF `.text` sizes are smaller or equal except for `tls`
(508 B vs 448 B, due to the initial-exec sequence). `load2` is 80 B vs 188 B,
`load3` 112 B vs 148 B, and `vararg2` 4,796 B vs 5,536 B.

CPU-time runtime comparisons are close on the stable workloads: `_bfmandel`
runs at roughly 1.02× C QBE on Linux and 1.03× on macOS, while `mandel` is
about 0.92× on Linux and 1.04× on macOS. Very short workloads are dominated by
process startup.

---

## FAQ

### Is QBE-Go production-ready?

Not yet. It is an active prototype with working Apple ARM64 and Linux ARM64
pipelines and a well-defined supported subset. Treat it as a solid foundation for experiments
and tooling, not as a replacement for a mature production compiler.

### Does it require CGO or a C compiler?

No CGO. The compiler and library are pure Go. A C compiler is only needed to
assemble/link generated assembly and to run the integration tests.

### Can I use it on Linux or Windows?

Yes for Linux on ARM64: use `-t arm64` to emit ELF/AAPCS64 assembly, and run
the integration suite on an ARM64 Linux host. Linux x86_64 has a supported
System V `amd64` target (`-t amd64`) covering scalars, aggregates, variadics,
initial-exec TLS, PIC data addressing, PIE executables, and shared libraries.
General-dynamic TLS/dlopen and Windows are not implemented.

### Can I use QBE-Go as a library?

Yes. The parser, IR, analyses, optimizations, code generator, and ARM64 target
are separate packages. See [Library Usage](#library-usage) for a complete
pipeline example.

### Why doesn't GVN merge loads across blocks?

GVN carries load facts across control-flow joins only when the same canonical
result is available from every predecessor. A store on any path invalidates
the corresponding root, and calls or unknown stores invalidate all remembered
loads. This is a conservative must-available analysis rather than a
field-sensitive points-to analysis.

### How do I add a new backend?

Implement the `arch.Target` interface and wire it into `cmd/qbe-go/main.go`. The interface
covers register configuration (`Registers`), register naming, ABI lowering,
function emission, and data emission. `arch/amd64` is a Linux System V
backend.

### Why are runtime tests opt-in?

They execute generated binaries. The default test path is intentionally safe
for CI and untrusted changes. The opt-in harness adds timeouts, CPU/file limits,
and capped output.

---

## Acknowledgements

Huge thanks to **Quentin Carbonneaux** for creating the original
[QBE](https://c9x.me/compile/). Its compact IR and backend design remain a model
of practical compiler engineering.

The test corpus is adapted from the upstream QBE test suite. QBE-Go is an
independent implementation and is not affiliated with the original QBE project.

## License

QBE-Go is licensed under the Apache License 2.0. See [LICENSE](LICENSE) for the
full text.
