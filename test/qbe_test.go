//go:build arm64 || (linux && amd64)

// Package test runs a curated subset of the upstream QBE test suite against
// the native backend: ARM64 (Mach-O or ELF/AAPCS64) or Linux/System V AMD64.
//
// Safety model:
//   - go test ./... only compiles and assembles files. No binary is executed.
//   - QBE_RUNTIME=1 enables execution.
//   - Runtime tests use a context timeout, a process-level CPU/file limit,
//     and a capped output writer. A runaway program cannot fill memory or
//     disk with output.
package test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ugurkorkmaz/qbe-go/test/harness"
)

// These are the upstream QBE tests that only use features implemented by
// the current ARM64 backend. They are compiled and assembled, but not
// executed, by default.
//
// dark.ssa is excluded because upstream QBE skips it on arm64_apple.
// queen.ssa is kept in the compile-only set because its runtime exceeds the
// default safety budget.
var compileTests = []string{
	"abi1.ssa",
	"abi2.ssa",
	"abi3.ssa",
	"abi4.ssa",
	"abi5.ssa",
	"abi6.ssa",
	"abi7.ssa",
	"abi8.ssa",
	"abi9.ssa",
	"alias1.ssa",
	"align.ssa",
	"cmp1.ssa",
	"collatz.ssa",
	"conaddr.ssa",
	"copy.ssa",
	"cprime.ssa",
	"cup.ssa",
	"double.ssa",
	"dynalloc.ssa",
	"echo.ssa",
	"env.ssa",
	"eucl.ssa",
	"euclc.ssa",
	"fixarg.ssa",
	"fold1.ssa",
	"fpcnv.ssa",
	"gvn1.ssa",
	"gvn2.ssa",
	"_gcm2.ssa",
	"ifc.ssa",
	"isel1.ssa",
	"isel2.ssa",
	"isel3.ssa",
	"isel4.ssa",
	"isel5.ssa",
	"isel6.ssa",
	"ldbits.ssa",
	"ldhoist.ssa",
	"load1.ssa",
	"load2.ssa",
	"load3.ssa",
	"loop.ssa",
	"mandel.ssa",
	"max.ssa",
	"mem1.ssa",
	"mem2.ssa",
	"mem3.ssa",
	"philv.ssa",
	"prime.ssa",
	"puts10.ssa",
	"queen.ssa",
	"rega1.ssa",
	"spill1.ssa",
	"strcmp.ssa",
	"strspn.ssa",
	"sum.ssa",
	"tls.ssa",
	"vararg1.ssa",
	"vararg2.ssa",
}

// Runtime tests are opt-in because they execute generated binaries. Every
// execution is CPU/time limited and its output is capped.
var runtimeTests = []string{
	"abi1.ssa",
	"abi2.ssa",
	"abi3.ssa",
	"abi4.ssa",
	"abi5.ssa",
	"abi6.ssa",
	"abi7.ssa",
	"abi8.ssa",
	"abi9.ssa",
	"alias1.ssa",
	"align.ssa",
	"cmp1.ssa",
	"collatz.ssa",
	"conaddr.ssa",
	"copy.ssa",
	"cprime.ssa",
	"cup.ssa",
	"double.ssa",
	"dynalloc.ssa",
	"echo.ssa",
	"env.ssa",
	"eucl.ssa",
	"euclc.ssa",
	"fixarg.ssa",
	"fold1.ssa",
	"fpcnv.ssa",
	"gvn1.ssa",
	"gvn2.ssa",
	"ifc.ssa",
	"isel1.ssa",
	"isel2.ssa",
	"isel3.ssa",
	"isel4.ssa",
	"isel5.ssa",
	"isel6.ssa",
	"ldbits.ssa",
	"ldhoist.ssa",
	"load1.ssa",
	"load2.ssa",
	"load3.ssa",
	"loop.ssa",
	"mandel.ssa",
	"max.ssa",
	"mem1.ssa",
	"mem2.ssa",
	"mem3.ssa",
	"philv.ssa",
	"prime.ssa",
	"puts10.ssa",
	"rega1.ssa",
	"spill1.ssa",
	"strcmp.ssa",
	"strspn.ssa",
	"sum.ssa",
	"tls.ssa",
	"vararg1.ssa",
	"vararg2.ssa",
}

// dark.ssa is skipped by upstream on arm64 because it deliberately walks the
// incoming stack frame. _chacha20.ssa is an upstream register-pressure stress
// test. The SysV AMD64 backend supports both, so run them there in addition to
// the shared corpus. _gcm2.ssa is compile-only: it exercises non-SSA input with
// cyclic definitions and must not hang the optimizer.
var amd64CompileTests = []string{"dark.ssa", "_chacha20.ssa"}
var amd64RuntimeTests = []string{"dark.ssa"}

// compileFile parses one .ssa file and runs the same compilation pipeline as
// the CLI. It returns the generated assembly.
func compileFile(t *testing.T, path string) []byte {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return harness.CompileSSA(t, src)
}

// limitedCommand runs a command with a context timeout and a combined
// stdout/stderr buffer. Output is capped by limitedWriter.
func limitedCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	const limit = 256 << 10
	var buf bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = &limitedWriter{w: &buf, limit: limit}
	cmd.Stderr = &limitedWriter{w: &buf, limit: limit}
	err := cmd.Run()
	if ctx.Err() != nil {
		return buf.Bytes(), fmt.Errorf("timed out: %w", ctx.Err())
	}
	return buf.Bytes(), err
}

// limitedWriter keeps at most limit bytes. Extra bytes are discarded, so a
// program that prints forever still cannot exhaust memory.
type limitedWriter struct {
	w       *bytes.Buffer
	limit   int
	dropped bool
}

// Write never returns a short count: exec treats a short write without an
// error as a broken stream. The extra data is simply dropped.
func (l *limitedWriter) Write(p []byte) (int, error) {
	n := len(p)
	if l.w.Len() >= l.limit {
		l.dropped = true
		return n, nil
	}
	remaining := l.limit - l.w.Len()
	if len(p) > remaining {
		l.dropped = true
		p = p[:remaining]
	}
	_, _ = l.w.Write(p)
	return n, nil
}

// TestOriginalCompile compiles and assembles every supported upstream test.
// It never runs the resulting object file.
func TestOriginalCompile(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler available")
	}
	tests := compileTests
	if runtime.GOARCH == "amd64" {
		tests = append(append([]string{}, compileTests...), amd64CompileTests...)
	}
	for _, name := range tests {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(".", name)
			asm := compileFile(t, path)

			dir := t.TempDir()
			asmPath := filepath.Join(dir, "out.s")
			if err := os.WriteFile(asmPath, asm, 0644); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			out, err := limitedCommand(ctx, "cc", "-c", asmPath, "-o", filepath.Join(dir, "out.o"))
			if err != nil {
				t.Fatalf("assemble failed: %v\n%s", err, out)
			}
		})
	}
}

// TestOriginalRuntime executes the opt-in runtime subset.
//
// Each test gets a fresh temp directory, a compiler invocation, and a
// 3-second process limit. Expected output is extracted from the upstream
// ">>> output" section; tests without output must exit with status 0.
func TestOriginalRuntime(t *testing.T) {
	if os.Getenv("QBE_RUNTIME") != "1" {
		t.Skip("set QBE_RUNTIME=1 to execute generated binaries")
	}
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler available")
	}
	tests := runtimeTests
	if runtime.GOARCH == "amd64" {
		tests = append(append([]string{}, runtimeTests...), amd64RuntimeTests...)
	}
	for _, name := range tests {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(".", name)
			asm := compileFile(t, path)
			driver := extractSection(t, path, "driver")
			expected := extractSection(t, path, "output")

			dir := t.TempDir()
			asmPath := filepath.Join(dir, "out.s")
			exePath := filepath.Join(dir, "out")
			if err := os.WriteFile(asmPath, asm, 0644); err != nil {
				t.Fatal(err)
			}
			src := []string{asmPath}
			if driver != "" {
				driverPath := filepath.Join(dir, "driver.c")
				if err := os.WriteFile(driverPath, []byte(driver+"\n"), 0644); err != nil {
					t.Fatal(err)
				}
				src = append([]string{driverPath}, src...)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			args := append([]string{"-g", "-o", exePath}, src...)
			out, err := limitedCommand(ctx, "cc", args...)
			if err != nil {
				t.Fatalf("link failed: %v\n%s", err, out)
			}

			// ulimit is a hard backstop in addition to the Go timeout.
			// Output is still captured through a capped writer.
			cmdCtx, cmdCancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cmdCancel()
			runOut, runErr := limitedCommand(cmdCtx, "/bin/sh", "-c",
				`ulimit -t 3; ulimit -f 64; exec "$1" a b c`, "sh", exePath)
			if cmdCtx.Err() != nil {
				t.Fatalf("runtime timeout (possible infinite loop)")
			}
			if expected != "" {
				got := strings.TrimRight(string(runOut), "\n")
				want := strings.TrimRight(expected, "\n")
				if got != want {
					t.Fatalf("output mismatch\nwant:\n%s\ngot:\n%s", want, got)
				}
				// QBE's harness ignores the exit status when output is
				// expected (a void $main may leave a nonzero w0).
				return
			}
			if runErr != nil {
				var exitErr *exec.ExitError
				if errors.As(runErr, &exitErr) {
					t.Fatalf("program returned %d", exitErr.ExitCode())
				}
				t.Fatalf("run failed: %v", runErr)
			}
		})
	}
}

// extractSection reads "# >>> name" ... "# <<<" blocks from an upstream test.
// Driver and output sections use comment lines, so the leading "# " is
// stripped before the text is used as C source or expected stdout.
func extractSection(t *testing.T, path, what string) string {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(src), "\n")
	var out []string
	on := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "# >>> "+what) {
			on = true
			continue
		}
		if strings.HasPrefix(trimmed, "# <<<") {
			on = false
			continue
		}
		if !on {
			continue
		}
		line = strings.TrimPrefix(line, "# ")
		line = strings.TrimSuffix(line, "#")
		out = append(out, line)
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n")
}
