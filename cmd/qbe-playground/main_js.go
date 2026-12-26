//go:build js && wasm

// Command qbe-playground exposes the QBE-Go compiler to the browser.
//
// It is built with GOOS=js GOARCH=wasm and publishes a single JavaScript
// function, qbeCompile, that compiles QBE IR to assembly without a server.
package main

import (
	"bytes"
	"fmt"
	"syscall/js"
	"time"

	"github.com/ugurkorkmaz/qbe-go/arch"
	"github.com/ugurkorkmaz/qbe-go/arch/amd64"
	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/arch/riscv64"
	"github.com/ugurkorkmaz/qbe-go/pipeline"
)

// version is overridden by the playground build with -ldflags -X main.version.
var version = "dev"

const maxInputBytes = 1 << 20 // 1 MiB

func main() {
	js.Global().Set("qbeCompile", js.FuncOf(compile))
	js.Global().Set("qbeVersion", version)
	js.Global().Set("qbeReady", true)
	select {}
}

// compile is the JavaScript-facing entry point.
//
// Signature: qbeCompile(source, target, optimize, debug) -> {
//
//	ok: boolean,
//	output: string,
//	error: string,
//	milliseconds: number,
//	bytes: number,
//
// }
func compile(_ js.Value, args []js.Value) (result any) {
	defer func() {
		if r := recover(); r != nil {
			result = errorResult(fmt.Sprintf("internal compiler panic: %v", r))
		}
	}()

	if len(args) == 0 || args[0].Type() != js.TypeString {
		return errorResult("missing QBE source")
	}
	source := args[0].String()
	if len(source) > maxInputBytes {
		return errorResult(fmt.Sprintf("input is too large (%d bytes; limit is %d)", len(source), maxInputBytes))
	}

	targetName := "arm64_apple"
	if len(args) > 1 && args[1].Type() == js.TypeString {
		targetName = args[1].String()
	}
	optimize := true
	if len(args) > 2 && args[2].Type() == js.TypeBoolean {
		optimize = args[2].Bool()
	}
	debug := false
	if len(args) > 3 && args[3].Type() == js.TypeBoolean {
		debug = args[3].Bool()
	}

	target, err := newTarget(targetName, debug)
	if err != nil {
		return errorResult(err.Error())
	}

	var out bytes.Buffer
	switch t := target.(type) {
	case *arm64.ARM64Target:
		t.Out = &out
		t.Debug = debug
		if debug {
			t.SourceFile = "playground.ssa"
		}
	case *amd64.AMD64Target:
		t.Out = &out
		t.Debug = debug
		if debug {
			t.SourceFile = "playground.ssa"
		}
	case *riscv64.RISCV64Target:
		t.Out = &out
		t.Debug = debug
		if debug {
			t.SourceFile = "playground.ssa"
		}
	}

	start := time.Now()
	err = pipeline.CompileSSAWithOptions([]byte(source), target, pipeline.Options{
		DisableOptimizations: !optimize,
	})
	elapsed := time.Since(start)
	if err != nil {
		return errorResult(err.Error())
	}

	res := js.Global().Get("Object").New()
	res.Set("ok", true)
	res.Set("output", out.String())
	res.Set("error", "")
	res.Set("milliseconds", float64(elapsed.Microseconds())/1000)
	res.Set("bytes", out.Len())
	return res
}

func newTarget(name string, debug bool) (arch.Target, error) {
	switch name {
	case "arm64":
		return &arm64.ARM64Target{Apple: false, Debug: debug}, nil
	case "arm64_apple":
		return &arm64.ARM64Target{Apple: true, Debug: debug}, nil
	case "amd64", "amd64_sysv":
		return &amd64.AMD64Target{Debug: debug}, nil
	case "riscv64":
		return &riscv64.RISCV64Target{Debug: debug}, nil
	default:
		return nil, fmt.Errorf("unsupported target %q", name)
	}
}

func errorResult(message string) js.Value {
	res := js.Global().Get("Object").New()
	res.Set("ok", false)
	res.Set("output", "")
	res.Set("error", message)
	res.Set("milliseconds", 0)
	res.Set("bytes", 0)
	return res
}
