//go:build darwin && arm64

package frontends_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/codegen"
	"github.com/ugurkorkmaz/qbe-go/opt"
	"github.com/ugurkorkmaz/qbe-go/parser"
	"github.com/ugurkorkmaz/qbe-go/test/frontends/bf"
)

type frontendCase struct {
	name       string
	compile    func([]byte) ([]byte, error)
	file       string
	stdin      string
	wantStdout string
}

var frontendCases = []frontendCase{
	{
		name:       "bf/hello",
		compile:    bf.Compile,
		file:       "bf/testdata/hello.bf",
		wantStdout: "Hello World!\n",
	},
	{
		name:       "bf/cat",
		compile:    bf.Compile,
		file:       "bf/testdata/cat.bf",
		stdin:      "hello\nworld\n",
		wantStdout: "hello\nworld\n",
	},
	{
		name:       "bf/multiply",
		compile:    bf.Compile,
		file:       "bf/testdata/multiply.bf",
		wantStdout: "F",
	},
	{
		name:       "bf/clear",
		compile:    bf.Compile,
		file:       "bf/testdata/clear.bf",
		wantStdout: "A",
	},
}

// TestFrontendCompile compiles every frontend case to assembly and assembles
// it with cc. Generated binaries are never executed in this test.
func TestFrontendCompile(t *testing.T) {
	requireCC(t)
	for _, tc := range frontendCases {
		t.Run(tc.name, func(t *testing.T) {
			ssa := compileFrontend(t, tc)
			asm := compileSSA(t, ssa)
			assemble(t, asm)
		})
	}
}

// TestFrontendRuntime executes frontend programs only when QBE_RUNTIME=1.
func TestFrontendRuntime(t *testing.T) {
	if os.Getenv("QBE_RUNTIME") != "1" {
		t.Skip("set QBE_RUNTIME=1 to execute generated binaries")
	}
	requireCC(t)
	for _, tc := range frontendCases {
		t.Run(tc.name, func(t *testing.T) {
			ssa := compileFrontend(t, tc)
			asm := compileSSA(t, ssa)
			got, err := runFrontend(t, asm, tc.stdin)
			if err != nil {
				t.Fatalf("run failed: %v\n%s", err, got)
			}
			want := strings.TrimRight(tc.wantStdout, "\n")
			got = strings.TrimRight(got, "\n")
			if got != want {
				t.Fatalf("output mismatch\nwant:\n%s\ngot:\n%s", want, got)
			}
		})
	}
}

func requireCC(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler available")
	}
}

func compileFrontend(t *testing.T, tc frontendCase) []byte {
	t.Helper()
	source, err := os.ReadFile(tc.file)
	if err != nil {
		t.Fatalf("read %s: %v", tc.file, err)
	}
	ssa, err := tc.compile(source)
	if err != nil {
		t.Fatalf("compile %s: %v", tc.name, err)
	}
	return ssa
}

// compileSSA runs the same backend pipeline as the CLI.
func compileSSA(t *testing.T, ssa []byte) []byte {
	t.Helper()
	p := parser.NewParser(string(ssa))
	funcs := p.Parse()
	if err := p.Err(); err != nil {
		t.Fatalf("parse generated SSA: %v\n%s", err, ssa)
	}

	target := &arm64.ARM64Target{Apple: true}
	var out bytes.Buffer
	target.Out = &out
	globals := p.GetGlobals()

	for _, d := range p.GetData() {
		target.EmitData(d)
	}
	for _, f := range funcs {
		analysis.Prepare(f)
		target.Simplify(f)
		opt.GVN(f)
		opt.DCE(f)
		opt.CopyProp(f)
		opt.PhiElim(f)
		codegen.Spill(f, target)
		target.ABI0(f)
		codegen.NewRegAllocator(f, target).Allocate()
		if err := target.Emit(f, globals); err != nil {
			t.Fatalf("emit generated SSA: %v", err)
		}
	}
	return out.Bytes()
}

func assemble(t *testing.T, asm []byte) {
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

func runFrontend(t *testing.T, asm []byte, stdin string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	asmPath := filepath.Join(dir, "out.s")
	exePath := filepath.Join(dir, "out")
	if err := os.WriteFile(asmPath, asm, 0644); err != nil {
		t.Fatal(err)
	}

	ccCtx, ccCancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer ccCancel()
	ccCmd := exec.CommandContext(ccCtx, "cc", "-g", "-o", exePath, asmPath)
	if out, err := limitedRun(ccCtx, ccCmd); err != nil {
		t.Fatalf("link failed: %v\n%s", err, out)
	}

	runCtx, runCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer runCancel()
	runCmd := exec.CommandContext(runCtx, "/bin/sh", "-c",
		`ulimit -t 3; ulimit -f 64; exec "$1" a b c`, "sh", exePath)
	runCmd.Stdin = strings.NewReader(stdin)
	out, err := limitedRun(runCtx, runCmd)
	if runCtx.Err() != nil {
		t.Fatalf("runtime timeout (possible infinite loop)")
	}
	return string(out), err
}

const outputLimit = 256 << 10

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
