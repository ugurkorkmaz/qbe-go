//go:build linux

// Package cproc_test validates QBE-Go with QBE IR emitted by cproc.
//
// These tests are opt-in because cproc is an external C compiler. Set CPROC
// to a cproc binary and keep its cproc-qbe companion in the same directory.
package cproc_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ugurkorkmaz/qbe-go/arch/amd64"
	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/pipeline"
	"github.com/ugurkorkmaz/qbe-go/test/harness"
)

func TestCPROCRuntime(t *testing.T) {
	cproc := os.Getenv("CPROC")
	if cproc == "" {
		t.Skip("set CPROC to a cproc binary to run cproc integration tests")
	}
	var err error
	cproc, err = exec.LookPath(cproc)
	if err != nil {
		t.Fatalf("CPROC: %v", err)
	}
	if _, err := os.Stat(cproc + "-qbe"); err != nil {
		t.Fatalf("cproc-qbe must be next to CPROC: %v", err)
	}
	harness.RequireCC(t)

	files, err := filepath.Glob("testdata/*.c")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no cproc test inputs")
	}
	for _, cfile := range files {
		name := strings.TrimSuffix(filepath.Base(cfile), ".c")
		t.Run(name, func(t *testing.T) {
			want, err := os.ReadFile("testdata/" + name + ".out")
			if err != nil {
				t.Fatal(err)
			}

			dir := t.TempDir()
			qbePath := filepath.Join(dir, name+".qbe")
			cmd := exec.Command(cproc, "-emit-qbe", "-o", qbePath, cfile)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("cproc: %v\n%s", err, out)
			}
			qbe, err := os.ReadFile(qbePath)
			if err != nil {
				t.Fatal(err)
			}

			asm := harness.CompileSSA(t, qbe)
			got, code := harness.Run(t, asm, "")
			if code != 0 {
				t.Fatalf("program returned %d\n%s", code, got)
			}
			if strings.TrimRight(got, "\n") != strings.TrimRight(string(want), "\n") {
				t.Fatalf("output mismatch\nwant:\n%s\ngot:\n%s", want, got)
			}
		})
	}
}

func TestCPROCGoldenIR(t *testing.T) {
	dir := os.Getenv("CPROC_SOURCE")
	if dir == "" {
		t.Skip("set CPROC_SOURCE to a cproc checkout to compile its golden QBE files")
	}
	files, err := filepath.Glob(filepath.Join(dir, "test", "*.qbe"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatalf("no cproc golden QBE files under %s", dir)
	}
	compiled := 0
	for _, path := range files {
		name := filepath.Base(path)
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			target := harness.Target()
			var out bytes.Buffer
			switch target := target.(type) {
			case *arm64.ARM64Target:
				target.Out = &out
			case *amd64.AMD64Target:
				target.Out = &out
			}
			if err := pipeline.CompileSSA(src, target); err != nil {
				if strings.Contains(err.Error(), "no functions or data found") {
					return
				}
				t.Fatalf("compile: %v", err)
			}
			compiled++
		})
	}
	if compiled == 0 {
		t.Fatal("no non-empty cproc golden QBE files compiled")
	}
}
