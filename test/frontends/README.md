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
Prepare -> Simplify -> GVN -> DCE -> CopyProp -> PhiElim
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
