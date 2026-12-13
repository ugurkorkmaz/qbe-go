# QBE-Go Playground

A browser playground that compiles QBE IR to ARM64 or AMD64 assembly with
QBE-Go. The compiler is built to WebAssembly and runs entirely in the page.

## Build and run

From the repository root:

```sh
go run ./cmd/qbe-dev playground -serve
```

The command builds `web/qbe-playground.wasm`, copies the matching
`wasm_exec.js` from the active Go toolchain, generates `web/examples.js` from
`examples/*.ssa`, and starts a local server at <http://127.0.0.1:8080/>.

Build without serving:

```sh
go run ./cmd/qbe-dev playground
```

Smoke-test the built compiler with Node:

```sh
node web/smoke_test.js
```

The generated `wasm_exec.js`, `qbe-playground.wasm`, and `examples.js` are not
committed. The example menu is generated from `examples/*.ssa`; adding a file
there and rebuilding is enough to make it appear in the playground. The wasm
files must be built with the same Go version; version mismatches between the Go
runtime and `wasm_exec.js` are not supported.

Opening `index.html` directly from disk does not work because browsers block
`fetch` for `file://` URLs. Always serve the directory over HTTP.

## Deployment

`.github/workflows/pages.yml` builds the playground and deploys this directory
to GitHub Pages on pushes to `main`. Enable **Settings → Pages → Build and
deployment → Source: GitHub Actions** once for the repository.
