//go:build linux && (amd64 || arm64)

// Package hare_test validates QBE-Go with QBE IR emitted by Hare's harec
// frontend.
package hare_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ugurkorkmaz/qbe-go/test/harness"
)

func TestHarecFunctions(t *testing.T) {
	harec := os.Getenv("HAREC")
	if harec == "" {
		t.Skip("set HAREC to a harec binary to run Hare integration tests")
	}
	var err error
	harec, err = exec.LookPath(harec)
	if err != nil {
		t.Fatalf("HAREC: %v", err)
	}
	harness.RequireCC(t)

	arch := map[string]string{
		"amd64": "x86_64",
		"arm64": "aarch64",
	}[runtime.GOARCH]
	if arch == "" {
		t.Skipf("harec integration is not implemented for %s", runtime.GOARCH)
	}

	dir := t.TempDir()
	qbePath := filepath.Join(dir, "functions.qbe")
	harePath := filepath.Join("testdata", "functions.ha")
	cmd := exec.Command(harec, "-a", arch, "-o", qbePath, harePath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("harec: %v\n%s", err, out)
	}
	qbe, err := os.ReadFile(qbePath)
	if err != nil {
		t.Fatal(err)
	}

	asm := harness.CompileSSA(t, qbe)
	asmPath := filepath.Join(dir, "functions.s")
	exePath := filepath.Join(dir, "functions")
	if err := os.WriteFile(asmPath, asm, 0644); err != nil {
		t.Fatal(err)
	}
	driver := filepath.Join("testdata", "functions.c")
	if out, err := exec.Command("cc", "-o", exePath, asmPath, driver).CombinedOutput(); err != nil {
		t.Fatalf("link: %v\n%s\n%s", err, out, asm)
	}
	got, err := exec.Command(exePath).CombinedOutput()
	if err != nil {
		t.Fatalf("run: %v\n%s", err, got)
	}
	want, err := os.ReadFile(filepath.Join("testdata", "functions.out"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimRight(string(got), "\n") != strings.TrimRight(string(want), "\n") {
		t.Fatalf("output mismatch\nwant:\n%s\ngot:\n%s", want, got)
	}
}
