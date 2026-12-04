// Command bfc compiles Brainfuck source to QBE SSA or ARM64 assembly.
//
// It is a test-only companion to the bf frontend in this directory.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/ugurkorkmaz/qbe-go/test/frontends/bf"
	"github.com/ugurkorkmaz/qbe-go/test/frontends/harness"
)

func main() {
	outPath := flag.String("o", "", "output file (default stdout)")
	emitSSA := flag.Bool("S", false, "emit QBE SSA instead of ARM64 assembly")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: bfc [-S] [-o output] input.bf")
		flag.PrintDefaults()
	}
	flag.Parse()

	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}

	source, err := os.ReadFile(flag.Arg(0))
	if err != nil {
		fatal(err)
	}

	ssa, err := bf.Compile(source)
	if err != nil {
		fatal(err)
	}

	output := ssa
	if !*emitSSA {
		output, err = harness.CompileSSA(ssa)
		if err != nil {
			fatal(err)
		}
	}

	if *outPath == "" {
		if _, err := os.Stdout.Write(output); err != nil {
			fatal(err)
		}
		return
	}
	if err := os.WriteFile(*outPath, output, 0644); err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "bfc:", err)
	os.Exit(1)
}
