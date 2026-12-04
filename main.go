package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"runtime"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/codegen"
	"github.com/ugurkorkmaz/qbe-go/opt"
	"github.com/ugurkorkmaz/qbe-go/parser"
)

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

	// 1. Parse SSA
	p := parser.NewParser(string(input))
	funcs := p.Parse()
	if err := p.Err(); err != nil {
		log.Fatalf("Parse error: %v", err)
	}
	data := p.GetData()

	if len(funcs) == 0 && len(data) == 0 {
		log.Fatalf("No functions or data found in input")
	}

	// 2. Setup Target
	var target *arm64.ARM64Target
	if *targetName == "arm64" {
		target = &arm64.ARM64Target{Apple: false}
	} else if *targetName == "arm64_apple" {
		target = &arm64.ARM64Target{Apple: true}
	} else {
		log.Fatalf("Unsupported target: %s", *targetName)
	}

	// 3. Setup Output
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

	// 4. Compile Pipeline
	globals := p.GetGlobals()
	for _, d := range data {
		target.EmitData(d)
	}
	for _, f := range funcs {
		analysis.Prepare(f)
		target.Simplify(f)
		opt.DCE(f)
		opt.PhiElim(f)
		codegen.Spill(f, target)
		target.ABI0(f)
		codegen.NewRegAllocator(f, target).Allocate()

		if err := target.Emit(f, globals); err != nil {
			log.Fatalf("Emit failed for %s: %v", f.Name, err)
		}
	}
}
