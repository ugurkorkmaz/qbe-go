# QBE test corpus

The `.ssa` and `.qbe` files in this directory are adapted from the upstream
[QBE](https://c9x.me/compile/) test suite. They are used to validate the
darwin/arm64_apple backend.

`qbe_test.go` contains two curated lists:

- `compileTests`: tests compiled to assembly and assembled with `cc -c`.
  Generated binaries are never executed by the default test run.
- `runtimeTests`: tests that are additionally executed when
  `QBE_RUNTIME=1` is set. Execution has a 3 second timeout, a CPU limit, and
  capped output.

Files starting with `_` are upstream developer/scratch tests and are not part
of the harness. Aggregate/HFA ABI, `blit`, and variadic calls are supported.
Tests using variadic function definitions, `env`, threads, or dark types are
kept for future work but are not included in either list yet.

`queen.ssa` is compile-only because its runtime exceeds the default safety
budget.

Run the tests with:

```sh
go test ./...
QBE_RUNTIME=1 go test ./test -run TestOriginalRuntime -v
```
