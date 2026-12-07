package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"runtime"

	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/ir"
	"github.com/ugurkorkmaz/qbe-go/pipeline"
)

// version is overridden by release builds with -ldflags -X main.version=...
var version = "dev"

// main implements the standalone .ssa -> assembly command.
//
// On macOS the default target is arm64_apple, because symbols and TLS use
// Mach-O conventions there. On other systems the default is plain arm64.
func main() {
	defaultTarget := "arm64"
	if runtime.GOOS == "darwin" {
		defaultTarget = "arm64_apple"
	}
	outPath := flag.String("o", "", "Output assembly file")
	targetName := flag.String("t", defaultTarget, "Target (arm64 for Linux ELF, arm64_apple for Mach-O)")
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

	// 1. Select a concrete backend. Only the ARM64 implementation exists
	// today; arm64_apple additionally enables Mach-O symbol/TLS rules.
	var target *arm64.ARM64Target
	if *targetName == "arm64" {
		target = &arm64.ARM64Target{Apple: false}
	} else if *targetName == "arm64_apple" {
		target = &arm64.ARM64Target{Apple: true}
	} else {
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
	target.Out = out
	target.Debug = *debug
	target.SourceFile = inputPath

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
