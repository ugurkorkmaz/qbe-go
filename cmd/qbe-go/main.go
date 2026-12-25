package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/ugurkorkmaz/qbe-go/arch"
	"github.com/ugurkorkmaz/qbe-go/arch/amd64"
	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/arch/riscv64"
	"github.com/ugurkorkmaz/qbe-go/ir"
	"github.com/ugurkorkmaz/qbe-go/pipeline"
)

// version is overridden by release builds with -ldflags -X main.version=...
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run is the testable command entry point. It returns the process exit code.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	err := runE(normalizeArgs(args), stdin, stdout, stderr)
	if err == nil {
		return 0
	}
	if errors.Is(err, flag.ErrHelp) {
		usage(stderr)
		return 0
	}
	var usageErr usageError
	if errors.As(err, &usageErr) {
		fmt.Fprintf(stderr, "qbe-go: %s\n\n", usageErr.msg)
		usage(stderr)
		return 2
	}
	fmt.Fprintf(stderr, "qbe-go: %v\n", err)
	return 1
}

type usageError struct {
	msg string
}

func (e usageError) Error() string { return e.msg }

func runE(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	def := defaultTarget()
	fs := flag.NewFlagSet("qbe-go", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var (
		outPath    string
		targetName string
		optLevel   string
		showVer    bool
		listTarget bool
		debugLines bool
		dumpIR     bool
	)
	fs.StringVar(&outPath, "o", "", "output file, or - for stdout")
	fs.StringVar(&targetName, "t", "", "target: arm64_apple, arm64, amd64")
	fs.StringVar(&optLevel, "O", "1", "optimization level (0 or 1)")
	fs.BoolVar(&showVer, "version", false, "print version and exit")
	fs.BoolVar(&listTarget, "targets", false, "list targets and exit")
	fs.BoolVar(&debugLines, "g", false, "emit source line debug directives")
	fs.BoolVar(&dumpIR, "dump-ir", false, "dump IR after each stage to stderr")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return usageError{msg: err.Error()}
	}

	if showVer {
		fmt.Fprintf(stdout, "qbe-go %s\n", version)
		return nil
	}
	if listTarget || targetName == "?" {
		printTargets(stdout)
		return nil
	}
	if optLevel != "0" && optLevel != "1" {
		return usageError{msg: fmt.Sprintf("invalid optimization level %q (use 0 or 1)", optLevel)}
	}
	if fs.NArg() != 1 {
		return usageError{msg: "expected exactly one input file (use - for stdin)"}
	}
	inputPath := fs.Arg(0)
	if targetName == "" {
		if def == "" {
			return usageError{msg: fmt.Sprintf("no default target for %s/%s; use -t", runtime.GOOS, runtime.GOARCH)}
		}
		targetName = def
	}
	target, err := newTarget(targetName)
	if err != nil {
		return usageError{msg: err.Error()}
	}

	input, err := readInput(inputPath, stdin)
	if err != nil {
		return err
	}

	var asm bytes.Buffer
	switch t := target.(type) {
	case *arm64.ARM64Target:
		t.Out = &asm
		if debugLines {
			t.Debug = true
			if inputPath != "-" {
				t.SourceFile = inputPath
			}
		}
	case *amd64.AMD64Target:
		t.Out = &asm
		if debugLines {
			t.Debug = true
			if inputPath != "-" {
				t.SourceFile = inputPath
			}
		}
	case *riscv64.RISCV64Target:
		t.Out = &asm
		if debugLines {
			t.Debug = true
			if inputPath != "-" {
				t.SourceFile = inputPath
			}
		}
	}

	opts := pipeline.Options{DisableOptimizations: optLevel == "0"}
	if dumpIR {
		opts.Debug = func(stage string, f *ir.Function) {
			fmt.Fprintf(stderr, "\n### IR after %s: %s\n", stage, f.Name)
			ir.Dump(stderr, f)
		}
	}
	if err := pipeline.CompileSSAWithOptions(input, target, opts); err != nil {
		return fmt.Errorf("compile %s: %w", inputPath, err)
	}

	if outPath == "" || outPath == "-" {
		_, err = stdout.Write(asm.Bytes())
		return err
	}
	return writeFileAtomic(outPath, asm.Bytes())
}

func newTarget(name string) (arch.Target, error) {
	switch name {
	case "arm64":
		return &arm64.ARM64Target{Apple: false}, nil
	case "arm64_apple":
		return &arm64.ARM64Target{Apple: true}, nil
	case "amd64", "amd64_sysv":
		return &amd64.AMD64Target{}, nil
	case "riscv64":
		return &riscv64.RISCV64Target{}, nil
	default:
		return nil, fmt.Errorf("unsupported target %q (use -targets)", name)
	}
}

func defaultTarget() string {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "darwin/arm64":
		return "arm64_apple"
	case "linux/arm64":
		return "arm64"
	case "linux/amd64":
		return "amd64"
	default:
		return ""
	}
}

func printTargets(w io.Writer) {
	fmt.Fprintln(w, "arm64_apple  macOS ARM64 (Mach-O)")
	fmt.Fprintln(w, "arm64        Linux ARM64 (ELF/AAPCS64)")
	fmt.Fprintln(w, "amd64        Linux x86_64 (ELF/System V)")
	fmt.Fprintln(w, "amd64_sysv   alias for amd64")
	fmt.Fprintln(w, "riscv64      Linux RISC-V 64-bit (ELF/RV64IMAFD)")
}

func readInput(path string, stdin io.Reader) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(stdin)
	}
	return os.ReadFile(path)
}

func writeFileAtomic(path string, data []byte) error {
	if path == os.DevNull {
		return nil
	}
	dir := filepath.Dir(path)
	base := filepath.Base(path)
	f, err := os.CreateTemp(dir, "."+base+".tmp-*")
	if err != nil {
		return fmt.Errorf("create output: %w", err)
	}
	name := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(name)
		}
	}()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("write output: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("write output: %w", err)
	}
	mode := os.FileMode(0644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.Chmod(name, mode); err != nil {
		return fmt.Errorf("set output mode: %w", err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("replace output: %w", err)
	}
	cleanup = false
	return nil
}

// normalizeArgs accepts the common -O0/-O1 spelling in addition to -O=0.
func normalizeArgs(args []string) []string {
	out := make([]string, 0, len(args))
	for _, arg := range args {
		if len(arg) > 2 && (strings.HasPrefix(arg, "-O") || strings.HasPrefix(arg, "--O")) &&
			arg[len(arg)-1] >= '0' && arg[len(arg)-1] <= '9' && !strings.Contains(arg, "=") {
			prefix := "-O="
			if strings.HasPrefix(arg, "--O") {
				prefix = "--O="
			}
			arg = prefix + arg[len(arg)-1:]
		}
		out = append(out, arg)
	}
	return out
}

func usage(w io.Writer) {
	host := defaultTarget()
	if host == "" {
		host = "none"
	}
	fmt.Fprintf(w, `Usage: qbe-go [options] <input.ssa | ->

Compile QBE SSA to assembly. Use "-" as the input path to read stdin.

Options:
  -o path       output file, or - for stdout (default: stdout)
  -t target     target: arm64_apple, arm64, amd64/amd64_sysv (default: %s)
  -O0           disable optimizations
  -O1           enable optimizations (default)
  -g            emit source line debug directives
  -dump-ir      dump IR after each pipeline stage to stderr
  -targets      list available targets and exit
  -version      print version and exit
  -h, -help     show this help

Examples:
  qbe-go -t amd64 -o add.s add.ssa
  cat add.ssa | qbe-go -t amd64 -o -
`, host)
}
