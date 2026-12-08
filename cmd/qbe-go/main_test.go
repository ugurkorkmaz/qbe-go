package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const addSSA = `export function w $add(w %a, w %b) {
@start
	%r =w add %a, %b
	ret %r
}
`

func TestNormalizeArgs(t *testing.T) {
	got := normalizeArgs([]string{"-O0", "-O1", "-O=1", "-O", "0", "-o", "x.s"})
	want := []string{"-O=0", "-O=1", "-O=1", "-O", "0", "-o", "x.s"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("arg %d: got %q, want %q", i, got[i], want[i])
		}
	}
}

func TestRunVersion(t *testing.T) {
	var out, errOut bytes.Buffer
	code := run([]string{"-version"}, strings.NewReader(""), &out, &errOut)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "qbe-go") {
		t.Fatalf("unexpected version output: %q", out.String())
	}
}

func TestRunMissingInput(t *testing.T) {
	var out, errOut bytes.Buffer
	code := run(nil, strings.NewReader(""), &out, &errOut)
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	if !strings.Contains(errOut.String(), "Usage:") {
		t.Fatalf("usage not printed: %q", errOut.String())
	}
}

func TestRunUnknownTarget(t *testing.T) {
	var out, errOut bytes.Buffer
	code := run([]string{"-t", "nope", "-"}, strings.NewReader(addSSA), &out, &errOut)
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	if !strings.Contains(errOut.String(), "unsupported target") {
		t.Fatalf("unexpected error: %q", errOut.String())
	}
}

func TestRunStdinCompile(t *testing.T) {
	target := defaultTarget()
	if target == "" {
		t.Skip("no default target on this host")
	}
	var out, errOut bytes.Buffer
	code := run([]string{"-t", target, "-O0", "-o", "-", "-"}, strings.NewReader(addSSA), &out, &errOut)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "add") {
		t.Fatalf("assembly does not mention add:\n%s", out.String())
	}
}

func TestRunAtomicOutput(t *testing.T) {
	target := defaultTarget()
	if target == "" {
		t.Skip("no default target on this host")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "out.s")
	var out, errOut bytes.Buffer
	if code := run([]string{"-t", target, "-o", path, "-"}, strings.NewReader(addSSA), &out, &errOut); code != 0 {
		t.Fatalf("initial compile exit %d: %s", code, errOut.String())
	}
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) == 0 {
		t.Fatal("empty output")
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"-t", target, "-o", path, "-"}, strings.NewReader("not valid"), &out, &errOut); code != 1 {
		t.Fatalf("invalid compile exit = %d, want 1", code)
	}
	second, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatal("failed compile replaced the existing output file")
	}
}

func TestAMD64SysVAlias(t *testing.T) {
	target, err := newTarget("amd64_sysv")
	if err != nil {
		t.Fatal(err)
	}
	if target.Name() != "amd64" {
		t.Fatalf("alias target name = %q, want amd64", target.Name())
	}
}

func TestRunDevNull(t *testing.T) {
	target := defaultTarget()
	if target == "" {
		t.Skip("no default target on this host")
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"-t", target, "-o", os.DevNull, "-"}, strings.NewReader(addSSA), &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
}
