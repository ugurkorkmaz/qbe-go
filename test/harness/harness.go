// Package harness contains shared compile/assemble/run helpers for the
// integration tests. It is test support code, not part of the compiler API.
package harness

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

	"github.com/ugurkorkmaz/qbe-go/arch"
	"github.com/ugurkorkmaz/qbe-go/arch/amd64"
	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/arch/riscv64"
	"github.com/ugurkorkmaz/qbe-go/pipeline"
)

const outputLimit = 256 << 10

// Target returns the native integration-test target. QBE_TARGET is an
// explicit override checked first; otherwise the host ABI is selected:
// amd64 on amd64 hosts, arm64 otherwise.
func Target() arch.Target {
	switch os.Getenv("QBE_TARGET") {
	case "riscv64_linux":
		return &riscv64.RISCV64Target{}
	case "arm64_apple":
		apple := runtime.GOOS == "darwin"
		return &arm64.ARM64Target{Apple: apple}
	case "arm64", "arm64_linux":
		return &arm64.ARM64Target{Apple: runtime.GOOS == "darwin"}
	}
	if runtime.GOARCH == "amd64" {
		return &amd64.AMD64Target{}
	}
	apple := runtime.GOOS == "darwin"
	return &arm64.ARM64Target{Apple: apple}
}

// RequireCC skips the test when no C compiler is available.
func RequireCC(t testing.TB) {
	t.Helper()
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler available")
	}
}

// CompileSSA compiles QBE SSA to ARM64 assembly with the full pipeline.
func CompileSSA(t testing.TB, ssa []byte) []byte {
	t.Helper()
	return CompileSSAWithOptions(t, ssa, pipeline.Options{})
}

// CompileSSAWithOptions compiles QBE SSA with explicit pipeline options.
func CompileSSAWithOptions(t testing.TB, ssa []byte, opts pipeline.Options) []byte {
	t.Helper()
	target := Target()
	var out bytes.Buffer
	switch t := target.(type) {
	case *arm64.ARM64Target:
		t.Out = &out
	case *amd64.AMD64Target:
		t.Out = &out
	case *riscv64.RISCV64Target:
		t.Out = &out
	}
	if err := pipeline.CompileSSAWithOptions(ssa, target, opts); err != nil {
		t.Fatalf("compile SSA: %v\n%s", err, ssa)
	}
	return out.Bytes()
}

// Assemble compiles assembly with cc -c. It never runs the result.
func Assemble(t testing.TB, asm []byte) {
	t.Helper()
	dir := t.TempDir()
	asmPath := filepath.Join(dir, "out.s")
	if err := os.WriteFile(asmPath, asm, 0644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "cc", "-c", asmPath, "-o", filepath.Join(dir, "out.o"))
	out, err := limitedRun(ctx, cmd)
	if err != nil {
		t.Fatalf("assemble failed: %v\n%s", err, out)
	}
}

// Run links assembly and executes it. It returns combined output and the
// process exit code. Runtime execution is bounded by timeout and resource
// limits.
func Run(t testing.TB, asm []byte, stdin string) (string, int) {
	t.Helper()
	dir := t.TempDir()
	asmPath := filepath.Join(dir, "out.s")
	exePath := filepath.Join(dir, "out")
	if err := os.WriteFile(asmPath, asm, 0644); err != nil {
		t.Fatal(err)
	}

	target := Target()
	cc := "cc"
	ccArgs := []string{"-g"}
	_, isCrossRISCV := target.(*riscv64.RISCV64Target)
	if isCrossRISCV && runtime.GOARCH != "riscv64" {
		cc = "riscv64-linux-gnu-gcc"
		// Link statically: qemu-riscv64 is started without a guest sysroot,
		// so a dynamic RISC-V loader cannot be found.
		ccArgs = append(ccArgs, "-static")
	}

	ccCtx, ccCancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer ccCancel()
	ccCmd := exec.CommandContext(ccCtx, cc, append(ccArgs, "-o", exePath, asmPath)...)
	if out, err := limitedRun(ccCtx, ccCmd); err != nil {
		t.Fatalf("link failed: %v\n%s", err, out)
	}

	runCtx, runCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer runCancel()
	var runCmd *exec.Cmd
	if isCrossRISCV && runtime.GOARCH != "riscv64" {
		runCmd = exec.CommandContext(runCtx, "qemu-riscv64", exePath, "a", "b", "c")
	} else {
		runCmd = exec.CommandContext(runCtx, "/bin/sh", "-c",
			`ulimit -t 3; ulimit -f 64; exec "$1" a b c`, "sh", exePath)
	}
	runCmd.Stdin = strings.NewReader(stdin)
	out, err := limitedRun(runCtx, runCmd)
	if runCtx.Err() != nil {
		t.Fatalf("runtime timeout (possible infinite loop)")
	}

	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			t.Fatalf("run failed: %v\n%s", err, out)
		}
	}
	return string(out), exitCode
}

type limitedWriter struct {
	w       *bytes.Buffer
	limit   int
	dropped bool
}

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

func limitedRun(ctx context.Context, cmd *exec.Cmd) ([]byte, error) {
	var buf bytes.Buffer
	cmd.Stdout = &limitedWriter{w: &buf, limit: outputLimit}
	cmd.Stderr = &limitedWriter{w: &buf, limit: outputLimit}
	err := cmd.Run()
	if ctx.Err() != nil {
		return buf.Bytes(), fmt.Errorf("timed out: %w", ctx.Err())
	}
	return buf.Bytes(), err
}
