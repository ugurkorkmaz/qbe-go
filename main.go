package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"runtime"

	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/pipeline"
)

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
	targetName := flag.String("t", defaultTarget, "Target architecture (arm64, arm64_apple)")
	flag.Parse()

	if flag.NArg() == 0 {
		fmt.Printf("Usage: qbe-go [-o output.s] [-t target] <input.ssa>\n")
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

	// 3. Parse, lower, and emit through the shared backend pipeline.
	if err := pipeline.CompileSSA(input, target); err != nil {
		log.Fatal(err)
	}
}
