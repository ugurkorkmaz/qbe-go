# Test frontends

This directory contains **test-only language frontends** for QBE-Go. Their job
is to produce QBE `.ssa` IR from small source languages, then push that IR
through the same backend pipeline used by the CLI. They are not part of the
`qbe-go` binary or the public API.

The first reference frontend is Brainfuck (`bf/`), which exercises loops, phis,
memory access, libc calls, and input/output.

## Layout

```text
test/frontends/
  frontends_test.go     # shared compile/assemble/run harness and test cases
  bf/
    bf.go               # Brainfuck -> QBE SSA
    bf_test.go          # parser/optimizer/codegen unit tests
    testdata/*.bf       # small programs
```

A frontend only needs to expose:

```go
func Compile(source []byte) (ssa []byte, err error)
```

The harness parses the returned SSA with the normal QBE-Go parser and runs:

```text
Prepare -> Simplify -> SCCP -> GVN -> MemoryOpt -> DCE -> CopyProp -> PhiElim
        -> Spill -> ABI0 -> RegAlloc -> Emit
```

## Test modes

Default tests are safe: they compile every generated program to assembly and
assemble it with `cc -c`, but never execute the binary.

```sh
go test ./test/frontends/...
```

Runtime tests are opt-in and resource-limited:

```sh
QBE_RUNTIME=1 go test ./test/frontends -run TestFrontendRuntime -v
```

Each runtime case gets a 3-second timeout, CPU/file limits, and capped output.
It uses the same safety model as the upstream QBE test corpus.

## Brainfuck examples

The reference frontend ships with a small, deliberately varied corpus. Every
program below is part of `frontendCases`, so it is compiled by default and
executed when `QBE_RUNTIME=1` is set.

| Program | Stdin | Expected output | What it exercises |
|---|---|---|---|
| `hello.bf` | — | `Hello World!\n` | Classic nested loops, pointer movement, output |
| `cat.bf` | `hello\nworld\n` | `hello\nworld\n` | Input, output, EOF stopping |
| `multiply.bf` | — | `F` | Arithmetic loop, pointer movement |
| `clear.bf` | — | `A` | `[-]` clear optimization |
| `count.bf` | — | `0123456789` | Loop counter and repeated output |
| `alphabet.bf` | — | `ABCDEFGHIJKLMNOPQRSTUVWXYZ` | Loop counter with character range |
| `reverse.bf` | `abc\n` | `\ncba` | Input loop, backward traversal, output |
| `wrapping.bf` | — | `A` | 8-bit cell wraparound |

Run them all:

```sh
QBE_RUNTIME=1 go test ./test/frontends -run TestFrontendRuntime -v
```

Or compile one manually:

```sh
go run ./test/frontends/bf/cmd/bfc \
  -o /tmp/count.s test/frontends/bf/testdata/count.bf
cc /tmp/count.s -o /tmp/count
/tmp/count
```

## Brainfuck CLI

The test-only `bfc` command compiles a `.bf` file to QBE SSA or ARM64
assembly.

```sh
# Build once.
go build -o /tmp/bfc ./test/frontends/bf/cmd/bfc

# Brainfuck -> ARM64 assembly.
/tmp/bfc -o hello.s test/frontends/bf/testdata/hello.bf

# Assemble, link, and run. The generated $main returns 0.
cc hello.s -o hello
./hello

# Brainfuck -> QBE SSA, then use the normal qbe-go CLI.
/tmp/bfc -S -o hello.ssa test/frontends/bf/testdata/hello.bf
go run ./cmd/qbe-go -t arm64_apple -o hello.s hello.ssa
cc hello.s -o hello
./hello
```

You can also avoid building the command:

```sh
go run ./test/frontends/bf/cmd/bfc -o hello.s hello.bf
```

`bfc` always targets the Apple ARM64 backend (`arm64_apple`). Use `-S` if you
want to inspect or post-process the generated QBE IR.

## Adding a language

1. Create a package under `test/frontends/<language>` that emits QBE SSA.
2. Keep the emitted function self-contained. For a runnable program, export a
   function named `$main` that returns an `int` status.
3. Add test programs under `<language>/testdata/`.
4. Add cases to `frontendCases` in `frontends_test.go`:

```go
{
	name:       "mylang/hello",
	compile:    mylang.Compile,
	file:       "mylang/testdata/hello.my",
	stdin:      "",
	wantStdout: "hello\n",
},
```

5. Add unit tests for parsing and code generation in the language package.
6. Run the default suite and, for programs that should execute, the opt-in
   runtime suite.

The generated SSA may use any backend feature supported by QBE-Go. Keeping the
frontends under `test/` ensures they remain part of the project's integration
coverage without expanding the production CLI.
