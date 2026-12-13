package devtool

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWritePlaygroundExamples(t *testing.T) {
	root := t.TempDir()
	examplesDir := filepath.Join(root, "examples")
	if err := os.MkdirAll(examplesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(examplesDir, "hello.ssa"), []byte("export function $main() {\n@start\n\tret\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(examplesDir, "fib.ssa"), []byte("export function $fib() {\n@start\n\tret\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(examplesDir, "notes.txt"), []byte("not an example"), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := t.TempDir()
	count, err := writePlaygroundExamples(root, outDir)
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("count = %d, want 2", count)
	}

	data, err := os.ReadFile(filepath.Join(outDir, playgroundExamples))
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	for _, want := range []string{"window.QBE_EXAMPLES", `"hello"`, `"fib"`, "export function $main()"} {
		if !strings.Contains(content, want) {
			t.Fatalf("examples.js does not contain %q:\n%s", want, content)
		}
	}
	if strings.Contains(content, "notes") {
		t.Fatalf("examples.js included a non-.ssa file:\n%s", content)
	}
}

func TestWritePlaygroundExamplesEmpty(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "examples"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := writePlaygroundExamples(root, t.TempDir()); err == nil {
		t.Fatal("expected an error when examples/ has no .ssa files")
	}
}
