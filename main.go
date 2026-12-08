package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"runtime"

	"github.com/ugurkorkmaz/qbe-go/arch"
	"github.com/ugurkorkmaz/qbe-go/arch/amd64"
	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/ir"
	"github.com/ugurkorkmaz/qbe-go/pipeline"
)

// version is overridden by release builds with -ldflags -X main.version=...
var version = "dev"

// main implements the standalone .ssa -> assembly command.
//
// On macOS the default target is arm64_apple, because symbols and TLS use
// Mach-O conventions there. Linux defaults to the host architecture.
func main() {
	defaultTarget := "arm64"
	if runtime.GOOS == "darwin" {
		defaultTarget = "arm64_apple"
	} else if runtime.GOOS == "linux" && runtime.GOARCH == "amd64" {
		defaultTarget = "amd64"
	}
	outPath := flag.String("o", "", "Output assembly file")
	targetName := flag.String("t", defaultTarget, "Target (arm64, arm64_apple, amd64)")
	showVersion := flag.Bool("version", false, "Print version and exit")
	debug := flag.Bool("g", false, "Emit source line debug directives")
	dumpIR := flag.Bool("dump-ir", false, "Dump IR after each pipeline stage to stderr")
	flag.Parse()

	if *showVersion {
		fmt.Printf("qbe-go %s\n", version)
		return
	}
	if flag.NArg() == 0 {
		fmt.Printf("Usage: qbe-go [-version] [-g] [-dump-ir] [-o output.s] [-t target] <input.ssa>\n")
		os.Exit(1)
	}

	inputPath := flag.Arg(0)
	input, err := os.ReadFile(inputPath)
	if err != nil {
		log.Fatalf("Failed to read input: %v", err)
	}

	// 1. Select a concrete backend.
	var target arch.Target
	switch *targetName {
	case "arm64":
		target = &arm64.ARM64Target{Apple: false}
	case "arm64_apple":
		target = &arm64.ARM64Target{Apple: true}
	case "amd64":
		target = &amd64.AMD64Target{}
	default:
		log.Fatalf("Unsupported target: %s", *targetName)
	}

	// 2. Write to stdout unless -o was supplied.
	var out io.Writer = os.Stdout
	if *outPath != "" {
		f, err := os.Create(*outPath)
		if err != nil {
			log.Fatalf("Failed to create output file: %v", err)
		}
		defer f.Close()
		out = f
	}
	switch t := target.(type) {
	case *arm64.ARM64Target:
		t.Out = out
		t.Debug = *debug
		t.SourceFile = inputPath
	case *amd64.AMD64Target:
		t.Out = out
	}

	// 3. Parse, lower, and emit through the shared backend pipeline.
	opts := pipeline.Options{}
	if *dumpIR {
		opts.Debug = func(stage string, f *ir.Function) {
			fmt.Fprintf(os.Stderr, "\n### IR after %s: %s\n", stage, f.Name)
			ir.Dump(os.Stderr, f)
		}
	}
	if err := pipeline.CompileSSAWithOptions(input, target, opts); err != nil {
		log.Fatal(err)
	}
}
