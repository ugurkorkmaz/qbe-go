<div align="center">

# QBE-Go

**A QBE compiler backend written in pure Go.**

Small enough to learn from. Real enough to build on.

[![CI](https://github.com/ugurkorkmaz/qbe-go/actions/workflows/ci.yml/badge.svg)](https://github.com/ugurkorkmaz/qbe-go/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/ugurkorkmaz/qbe-go?sort=semver)](https://github.com/ugurkorkmaz/qbe-go/releases/latest)
[![Go Reference](https://pkg.go.dev/badge/github.com/ugurkorkmaz/qbe-go.svg)](https://pkg.go.dev/github.com/ugurkorkmaz/qbe-go)
[![License](https://img.shields.io/badge/license-Apache%202.0-blue.svg)](LICENSE)

</div>

QBE-Go is a **QBE compiler backend written in pure Go**. The Go library and CLI
compile [QBE](https://c9x.me/compile/) IR (`.ssa`), a compact SSA intermediate
language, into native assembly for **Apple Silicon (macOS ARM64)**, **Linux
ARM64**, and **Linux AMD64 (x86-64)**, plus a staged **RISC-V** backend. Its
complete pipeline includes a parser, analyses, optimizer, spiller, register
allocator, ABI lowering, and emitter, all using the Go standard library alone:
no CGO, no third-party modules, and no hidden code generator.

Use QBE-Go as a standalone command-line compiler, embed it as a Go library, or
try the browser playground. The codebase is readable end-to-end for learning
how a real compiler backend fits together.

> **Status: v0.18.0, pre-1.0.** macOS ARM64 is the primary target; Linux ARM64
> and Linux AMD64 are supported and CI-tested; RISC-V (`riscv64`) is staged and
> limited to a small integer scalar subset with direct calls. QBE-Go passes the 59-test
> upstream-derived corpus on ARM64, 61 tests on AMD64, cproc's C integration
> suite, and all 39 tests in Hare's own test suite. Runtime performance is at
> parity with C QBE on representative workloads. The public API may still
> evolve before v1.0.

**Try it in the browser:** [QBE-Go Playground](https://ugurkorkmaz.github.io/qbe-go/)

**Jump to:** [Quick start](#quick-start-compile-qbe-ir-to-assembly) · [Playground](#can-i-try-qbe-go-in-the-browser) · [Targets](#which-targets-does-qbe-go-support) · [Performance](#how-does-qbe-go-perform) · [Library use](#how-do-i-use-qbe-go-as-a-go-library) · [FAQ](#qbe-go-faq) · [Documentation](#documentation)

---

## Why use QBE-Go?

- **Pure Go, zero dependencies.** The compiler has no CGO and no external Go
  modules. A C compiler is only needed to assemble and link the generated
  assembly.
- **A real backend, not a demo.** It implements SSA construction and
  verification, SCCP, GVN, memory optimization, copy propagation, phi
  elimination, loop-aware spilling, graph-coloring register allocation, ABI
  lowering, Mach-O/ELF emission, TLS, variadics, aggregates, and debug line
  information.
- **Proven against real compilers.** cproc turns C into QBE IR and QBE-Go
  compiles it; Hare's `harec` does the same for Hare. Both run end-to-end in CI,
  including Hare's full 39-test suite.
- **Compact output.** On the 59-test ARM64 corpus, QBE-Go emits **13,292 B** of
  `.text` versus **15,904 B** for C QBE 1.3. On AMD64 it is 13,027 B versus
  13,248 B.
- **Safe tests by default.** `go test ./...` compiles and assembles, but never
  executes generated binaries. Runtime tests are opt-in and resource-limited.
- **Hackable by design.** Every stage is a package you can call directly,
  replace, or study. The IR is small, explicit, and documented.

## Quick start: compile QBE IR to assembly

### Requirements

- Go **1.25.5 or newer**
- macOS on Apple Silicon, Linux ARM64, or Linux x86-64
- A C compiler (`cc`) for assembling and linking generated assembly

The compiler itself does not need a C compiler or CGO.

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

### Compile your first function

Create `add.ssa`:

```qbe
export function w $add(w %a, w %b) {
@start
	%c =w add %a, %b
	ret %c
}
```

Compile it to ARM64 assembly:

```sh
./qbe-go -o add.s add.ssa
```

Create a C driver:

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

The input is ordinary QBE IR; the output is ordinary platform assembly. On
macOS, the exported QBE symbol `$add` becomes the Mach-O symbol `_add`:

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

This builds the compiler, compiles `examples/hello.ssa`, links it with `cc`, and
runs it:

```text
Hello from QBE-Go!
```

### Can I try QBE-Go in the browser?

The same compiler also runs in the browser through WebAssembly:

```sh
go run ./cmd/qbe-dev playground -serve
```

Open <http://127.0.0.1:8080/>, edit QBE IR, and inspect the generated assembly.
The playground builds `web/qbe-playground.wasm`, copies the matching
`wasm_exec.js` from the active Go toolchain, and generates its example menu from
`examples/*.ssa`. See [`web/README.md`](web/README.md) for build and deployment
details.

### Run the tests

```sh
# Compile and assemble the corpus. Generated binaries are not executed.
go test ./...

# Execute the runtime subset with timeouts and resource limits.
QBE_RUNTIME=1 go test -count=1 ./test/... -timeout 400s

# Compile-time benchmarks.
go test ./bench -bench . -benchmem
```

---

## QBE-Go at a glance

| | |
|---|---|
| **Latest release** | v0.18.0 |
| **Language** | Go 1.25.5+ |
| **Primary target** | `darwin/arm64` (`arm64_apple`) |
| **Other targets** | `linux/arm64` (`arm64`), `linux/amd64` (`amd64`), staged `linux/riscv64` (`riscv64`) |
| **Input** | QBE `.ssa` text or the Go builder API |
| **Output** | ARM64 Mach-O/ELF assembly, AMD64 ELF assembly, staged RISC-V ELF assembly |
| **Dependencies** | Go standard library only |
| **C compiler** | Only for assembling/linking tests and generated programs |
| **Tests** | 59-test ARM64 corpus, 61-test AMD64 corpus, cproc, Hare 39/39 |
| **License** | Apache 2.0 |

## How does the QBE-Go compiler work?

```text
 QBE .ssa
    │
    ▼
 parser ──► analyse ──► optimize ──► spill ──► ABI lower ──► register alloc ──► emit
                                                                                  │
                                                                                  ▼
                                                                         ARM64 / AMD64 .s
```

The CLI is a thin wrapper around `pipeline.CompileSSA`; the test harness,
benchmarks, and language frontends use the same path. A typical run looks like
this:

1. **Parse** the `.ssa` text into functions, blocks, phis, instructions, and
   data objects.
2. **Analyse** the CFG, dominators, liveness, loop depth, and use/def chains.
3. **Optimize** with SCCP, GVN, memory forwarding, dead-store elimination,
   allocation promotion, DCE, and copy propagation.
4. **Lower** phis, blits, and target-specific patterns.
5. **Spill and allocate** under real register pressure, then lower the target
   ABI.
6. **Emit** assembly and verify the IR along the way.

The pipeline is described stage by stage in
[`docs/architecture.md`](docs/architecture.md).

## Which targets does QBE-Go support?

| Target | CLI name | Status | What it covers |
|---|---|---|---|
| macOS ARM64 | `arm64_apple` | **Primary** | Mach-O, Apple ARM64 ABI, `@PAGE`/`@PAGEOFF`, TLS descriptors, Apple variadics, `env` in `x9` |
| Linux ARM64 | `arm64` | **Supported** | ELF/AAPCS64, PIE executables, startup-loaded shared libraries, initial-exec TLS |
| Linux AMD64 | `amd64`, `amd64_sysv` | **Supported** | System V ABI, register/stack aggregates, `sret`, variadics, PIE/shared-library data addressing, initial-exec TLS |
| Linux RISC-V 64 | `riscv64` | **Staged** | Limited integer scalar subset and direct calls; no floating-point, aggregates, variadics, or stack arguments. Linux QEMU smoke test exists |
| Other targets | — | Not implemented | Windows, 32-bit targets |

List them from the CLI:

```sh
./qbe-go -targets
```

## How does QBE-Go perform?

All ratios are QBE-Go divided by C QBE 1.3, so **lower is better**. Measurements
come from an Apple M1 development machine (December 2026); absolute times will
vary by host.

| Measurement | QBE-Go | C QBE 1.3 | Ratio |
|---|---:|---:|---:|
| ARM64 corpus `.text` | 13,292 B | 15,904 B | **0.84x** |
| AMD64 corpus `.text` | 13,027 B | 13,248 B | **0.98x** |
| Runtime, selected workloads | — | — | **~1.0x** |
| Compile work, total | 76 ms | 49 ms | **~1.5x** |
| Compile work, `_bf99` | 13 ms | 7.1 ms | **~1.8x** |
| Compile work, `_bfmandel` | 59 ms | 37.5 ms | **~1.6x** |

"Compile work" excludes process startup and uses median wall time, so it
measures the compiler rather than the Go runtime's startup floor. Normal SSA
input is fast: `BenchmarkCompileMandel` is about **0.1 ms/op**, including
verification and optimization.

The remaining compile-time gap is concentrated in very large legacy non-SSA
inputs. Recent work cut `_bfmandel` allocations from roughly 83 MB to 26 MB per
compile and reduced the total compile-work ratio from about 4.8x to roughly
1.5x. See
[`docs/performance.md`](docs/performance.md) for methodology and raw numbers.

## Which language frontends work with QBE-Go?

QBE-Go is not only tested on hand-written IR. It compiles output from real
language frontends:

- **cproc** (`C11`) emits QBE IR for C programs. QBE-Go compiles that IR, and
  CI runs cproc's runtime suite plus its golden `.qbe` corpus on Linux AMD64 and
  ARM64.
- **Hare** uses QBE as its backend. CI builds a pinned `harec` and runs Hare's
  complete test suite through QBE-Go: **39/39 tests pass on both AMD64 and
  ARM64**.
- **Brainfuck** is a small test-only frontend in `test/frontends/bf`. Its `bfc`
  CLI (`test/frontends/bf/cmd/bfc`) compiles Brainfuck and can emit SSA with
  `-S` (defaulting to ARM64 assembly). It is a worked example of emitting QBE IR
  from another language and running it through the normal pipeline; see
  [`docs/testing.md`](docs/testing.md).

If you are writing a frontend, QBE-Go gives you a compact IR, a parser for
existing `.ssa`, and a reusable `pipeline` package.

## How do I use QBE-Go as a Go library?

Compile parsed `.ssa` input with the same pipeline as the CLI:

```go
package main

import (
	"bytes"
	"log"
	"os"

	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/pipeline"
)

func main() {
	src, err := os.ReadFile("input.ssa")
	if err != nil {
		log.Fatal(err)
	}

	target := &arm64.ARM64Target{Apple: true}
	var out bytes.Buffer
	target.Out = &out

	if err := pipeline.CompileSSA(src, target); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("out.s", out.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
}
```

You can also build IR directly with `builder.Builder` and run `analysis.SSA`
before compiling. See [`docs/library.md`](docs/library.md) for a complete
example and embedding notes.

## CLI

```text
qbe-go [options] <input.ssa | ->
```

| Flag | Default | Description |
|---|---|---|
| `-o` | stdout | Output file; use `-` for stdout. File output is written atomically after a successful compile. |
| `-t` | host target | `arm64_apple`, `arm64`, `amd64`, or staged `riscv64` (`amd64_sysv` is an alias). Use `-targets` to list them. |
| `-O0` | off | Disable the optimization pipeline. |
| `-O1` | on | Enable optimizations. |
| `-g` | off | Emit `.file`/`.loc` source line directives. |
| `-dump-ir` | off | Dump IR after each pipeline stage to stderr. |
| `-targets` | off | List available targets and exit. |
| `-version` | off | Print the build version and exit. |

Examples:

```sh
./qbe-go input.ssa > out.s
cat input.ssa | ./qbe-go -t amd64 -o - -
./qbe-go -O0 -o out.s input.ssa
./qbe-go -g -o out.s input.ssa
```

Flags follow Go's standard `flag` package behavior and must appear before the
input path. Parse and compile errors return exit code 2 and 1 respectively. A
failed compile leaves an existing `-o` file untouched.

## Testing

The test suite is split into a safe default path and opt-in execution:

```sh
# Compile and assemble only. No generated binary is run.
go test -count=1 ./...

# Execute generated programs with timeouts, CPU/file limits, and capped output.
QBE_RUNTIME=1 go test -count=1 ./test/... -timeout 400s
```

The default path covers the upstream-derived corpus, semantic and differential
tests, register-pressure cases, ABI tests, fuzzing seeds, and frontend
compilation. Runtime tests add real execution, including cproc and Hare
integration when their binaries are available.

CI runs five required checks: macOS ARM64, Linux ARM64, Linux build/AMD64,
fuzz smoke, and coverage. The macOS check includes a performance budget for
corpus size and compile work; the Linux check enforces the AMD64 size budget.
See [`docs/testing.md`](docs/testing.md) for corpus details, integration
commands, fuzzing, and the CI/release workflow.

## Benchmarks

The `bench/` package measures parsing and the full compile pipeline. The
developer CLI compares QBE-Go against a C QBE binary without shell helpers:

```sh
go run ./cmd/qbe-dev bench size -qbe /opt/homebrew/bin/qbe
go run ./cmd/qbe-dev bench time -qbe /opt/homebrew/bin/qbe
go run ./cmd/qbe-dev bench runtime -qbe /opt/homebrew/bin/qbe
go run ./cmd/qbe-dev bench budget -qbe /opt/homebrew/bin/qbe
go run ./cmd/qbe-dev bench all -qbe /opt/homebrew/bin/qbe
```

`bench size` reads object sizes directly from ELF/Mach-O files. `bench time`
reports median wall time and compile work after subtracting the empty-function
startup floor. `bench runtime` checks output parity and reports child-process
CPU time. `bench budget` enforces the CI ceilings for corpus size and compile
work. Run `go run ./cmd/qbe-dev bench <command> -h` for flags.

## How does QBE-Go compare with C QBE?

| | C QBE 1.3 | QBE-Go |
|---|---|---|
| Implementation | C99 | Go |
| Input | `.ssa` text | `.ssa` text + Builder API |
| Targets | AMD64, ARM64, RISC-V | ARM64 Apple/Linux, Linux AMD64, staged RISC-V |
| Dependencies | libc | Go standard library |
| Aggregates | Full | AAPCS64 aggregates/HFAs; SysV AMD64 register, memory, and `sret` |
| Variadics | Full | ARM64 and SysV AMD64 calls/definitions |
| TLS / `env` | Available | Mach-O/ELF initial-exec TLS; AMD64 TLS; QBE `env` |
| Debug lines | Yes | `.file`/`.loc` on ARM64 and AMD64 |
| Tests | Upstream suite | Curated corpus + cproc + Hare + generated tests |
| Goal | Production backend | Readable, hackable Go backend |

QBE-Go is not a drop-in replacement for every QBE feature. It implements the
subset exercised by the upstream corpus, cproc, and Hare, and verifies it
against real C and Hare programs. See
[`docs/compatibility.md`](docs/compatibility.md) for the full supported subset,
known exclusions, and roadmap.

## Limitations

- **Pre-1.0.** Package APIs may change before v1.0. Pin a release if you depend
  on them.
- **Target scope.** Windows and 32-bit targets are not implemented. AMD64
  support is Linux/System V only. RISC-V (`riscv64`) is staged: it covers only a
  limited integer scalar subset and direct calls, with no floating-point,
  aggregates, variadics, or stack arguments.
- **TLS scope.** Initial-exec TLS works for executables and startup-loaded
  shared libraries. General-dynamic TLS for `dlopen`/plugins is not implemented.
- **Conservative alias analysis.** GVN and memory optimization use alias roots,
  not full points-to analysis. Store forwarding and DSE are deliberately
  conservative.
- **Runtime tests are opt-in.** This is a safety feature, not an omission.

## Documentation

| Document | What is inside |
|---|---|
| [`docs/architecture.md`](docs/architecture.md) | Full pipeline, pass order, code generation, repository layout |
| [`docs/targets-and-abi.md`](docs/targets-and-abi.md) | Target details, ARM64/AMD64 ABI, aggregates, TLS, debug info |
| [`docs/testing.md`](docs/testing.md) | Corpus, runtime suite, cproc/Hare integration, fuzzing, CI, releases |
| [`docs/performance.md`](docs/performance.md) | Benchmark methodology, compile-time and code-size results |
| [`docs/library.md`](docs/library.md) | Embedding QBE-Go and building IR with the builder |
| [`docs/compatibility.md`](docs/compatibility.md) | Supported QBE subset, exclusions, C QBE comparison, FAQ |
| [`docs/stability.md`](docs/stability.md) | Public API, semver policy, target support, v1.0 criteria |
| [`web/README.md`](web/README.md) | Browser playground build, local server, and GitHub Pages deployment |

## Development

```sh
gofmt -w .
go vet ./...
go test -count=1 ./...
QBE_RUNTIME=1 go test -count=1 ./test/... -timeout 400s
go test ./bench -bench . -benchmem -count=3
```

`qbe-dev` wraps the common workflows:

```sh
go run ./cmd/qbe-dev test
go run ./cmd/qbe-dev test -runtime
go run ./cmd/qbe-dev bench all -qbe /path/to/qbe
go run ./cmd/qbe-dev example
```

Pull requests are the validation gate. `main` requires a pull request and all
five CI checks; post-merge CI is intentionally disabled. The CI workflow pins
all GitHub Actions to commit SHAs.

See [`CONTRIBUTING.md`](CONTRIBUTING.md) for the development workflow,
[`SECURITY.md`](SECURITY.md) for private vulnerability reporting, and
[`docs/stability.md`](docs/stability.md) for the public API and release policy.

## QBE-Go FAQ

### Is QBE-Go production-ready?

It is pre-1.0 but tested far beyond a toy. The supported targets pass the
upstream-derived corpus, real cproc and Hare programs, and runtime parity
checks. Use a pinned release for production work and expect API changes before
v1.0.

### Does it need CGO or a C compiler?

No CGO. The compiler and library are pure Go. A C compiler is only needed to
assemble and link generated assembly, and to run the integration tests.

### How is QBE-Go different from the original C QBE?

QBE-Go is an independent backend implementation in Go, focused on readability
and hackability. It follows QBE's IR and implements the subset exercised by the
upstream corpus, cproc, and Hare rather than every QBE feature. See
[How does QBE-Go compare with C QBE?](#how-does-qbe-go-compare-with-c-qbe) and
[`docs/compatibility.md`](docs/compatibility.md).

### Can I use it on Linux?

Yes. Use `-t arm64` for Linux ARM64 or `-t amd64` for Linux x86-64. Both
targets support PIE executables and startup-loaded shared libraries.

### Can I use QBE-Go as a Go library?

Yes. The parser, IR, analyses, optimizations, code generator, and target
backends are exposed as Go packages. For parsed `.ssa` input, the recommended
embedding path is `pipeline.CompileSSA`; see
[How do I use QBE-Go as a Go library?](#how-do-i-use-qbe-go-as-a-go-library)
and [`docs/library.md`](docs/library.md).

### Does QBE-Go compile C or other languages directly?

No. QBE-Go compiles QBE IR. A language frontend must lower its source language
to `.ssa` first: cproc does this for C11, and Hare's `harec` does it for Hare.
Both are tested end-to-end in CI; there is also a small Brainfuck example
frontend.

### Can I try QBE-Go without installing it?

Yes. The [QBE-Go Playground](https://ugurkorkmaz.github.io/qbe-go/) compiles QBE
IR to assembly in the browser with WebAssembly. You can also run the playground
locally with `go run ./cmd/qbe-dev playground -serve`; see
[`web/README.md`](web/README.md).

### How do I add a new backend?

Implement the `arch.Target` interface and wire it into `cmd/qbe-go/main.go`.
`arch/amd64` is a complete second backend and a useful reference. See
[`docs/architecture.md`](docs/architecture.md).

### Why are runtime tests opt-in?

They execute generated binaries. The default test path is intentionally safe
for CI and untrusted changes. The opt-in harness adds timeouts, CPU/file limits,
and capped output.

## Acknowledgements

QBE-Go would not exist without **Quentin Carbonneaux**'s original
[QBE](https://c9x.me/compile/). Its compact IR and backend design remain a model
of practical compiler engineering.

The test corpus is adapted from the upstream QBE test suite. QBE-Go is an
independent implementation and is not affiliated with the original QBE project.

## License

QBE-Go is licensed under the Apache License 2.0. See [LICENSE](LICENSE) for the
full text.
