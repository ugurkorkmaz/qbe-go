//go:build !js || !wasm

// Command qbe-playground is the browser-facing QBE-Go compiler. The real
// entry point only builds for js/wasm; this stub keeps host builds and
// "go test ./..." working.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "qbe-playground must be built with GOOS=js GOARCH=wasm")
	fmt.Fprintln(os.Stderr, "run: go run ./cmd/qbe-dev playground -serve")
	os.Exit(2)
}
