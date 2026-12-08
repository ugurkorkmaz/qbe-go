//go:build arm64 && (darwin || linux)

package arm64_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/pipeline"
)

func compileSSA(t *testing.T, src string, apple bool) []byte {
	t.Helper()
	var asm bytes.Buffer
	target := &arm64.ARM64Target{Apple: apple, Out: &asm}
	if err := pipeline.CompileSSA([]byte(src), target); err != nil {
		t.Fatalf("compile: %v\n%s", err, asm.String())
	}
	return asm.Bytes()
}

// TestSharedLibraryPIC checks that exported data, thread-local data, and
// function addresses work from a startup-loaded shared library.
func TestSharedLibraryPIC(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler available")
	}
	apple := runtime.GOOS == "darwin"
	const src = `export data $msg = { b "ok", b 0 }
thread data $tlsv = { w 7 }
export function w $value() {
@start
	%p =l add thread $tlsv, 0
	%v =w load %p
	ret %v
}
export function l $addr() {
@start
	ret $msg
}
`
	asm := compileSSA(t, src, apple)
	dir := t.TempDir()
	asmPath := filepath.Join(dir, "lib.s")
	mainPath := filepath.Join(dir, "main.c")
	exePath := filepath.Join(dir, "app")
	libPath := filepath.Join(dir, "libqbe.so")
	args := []string{"-shared", "-fPIC"}
	if apple {
		libPath = filepath.Join(dir, "libqbe.dylib")
		args = []string{"-dynamiclib"}
	}
	args = append(args, "-o", libPath, asmPath)
	if err := os.WriteFile(asmPath, asm, 0644); err != nil {
		t.Fatal(err)
	}
	const main = `#include <stdio.h>
extern int value(void);
extern const char *addr(void);
int main(void) { printf("%d %s\n", value(), addr()); return 0; }
`
	if err := os.WriteFile(mainPath, []byte(main), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cc", args...).CombinedOutput(); err != nil {
		t.Fatalf("shared link: %v\n%s\n%s", err, out, asm)
	}
	link := exec.Command("cc", "-o", exePath, mainPath,
		"-L"+dir, "-lqbe", "-Wl,-rpath,"+dir)
	if out, err := link.CombinedOutput(); err != nil {
		t.Fatalf("main link: %v\n%s", err, out)
	}
	out, err := exec.Command(exePath).CombinedOutput()
	if err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	if string(out) != "7 ok\n" {
		t.Fatalf("unexpected output: %q", out)
	}
}

// TestSharedLibraryExternalData checks that a shared library can address a
// global defined by the executable.
func TestSharedLibraryExternalData(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler available")
	}
	apple := runtime.GOOS == "darwin"
	const src = `export function w $read_ext() {
@start
	%v =w load $ext
	ret %v
}
`
	asm := compileSSA(t, src, apple)
	dir := t.TempDir()
	asmPath := filepath.Join(dir, "lib.s")
	mainPath := filepath.Join(dir, "main.c")
	exePath := filepath.Join(dir, "app")
	libPath := filepath.Join(dir, "libqbe.so")
	args := []string{"-shared", "-fPIC"}
	if apple {
		libPath = filepath.Join(dir, "libqbe.dylib")
		args = []string{"-dynamiclib", "-Wl,-undefined,dynamic_lookup"}
	}
	args = append(args, "-o", libPath, asmPath)
	if err := os.WriteFile(asmPath, asm, 0644); err != nil {
		t.Fatal(err)
	}
	const main = `int ext = 11;
extern int read_ext(void);
int main(void) { return read_ext() != 11; }
`
	if err := os.WriteFile(mainPath, []byte(main), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cc", args...).CombinedOutput(); err != nil {
		t.Fatalf("shared link: %v\n%s\n%s", err, out, asm)
	}
	link := exec.Command("cc", "-o", exePath, mainPath,
		"-L"+dir, "-lqbe", "-Wl,-rpath,"+dir)
	if out, err := link.CombinedOutput(); err != nil {
		t.Fatalf("main link: %v\n%s", err, out)
	}
	if out, err := exec.Command(exePath).CombinedOutput(); err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
}

// TestExternalTLS checks thread-local addressing for a variable defined by the
// C driver rather than the QBE translation unit.
func TestExternalTLS(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler available")
	}
	apple := runtime.GOOS == "darwin"
	const src = `export function w $get() {
@start
	%p =l add thread $ext, 0
	%v =w load %p
	ret %v
}
`
	asm := compileSSA(t, src, apple)
	dir := t.TempDir()
	asmPath := filepath.Join(dir, "out.s")
	mainPath := filepath.Join(dir, "main.c")
	exePath := filepath.Join(dir, "app")
	if err := os.WriteFile(asmPath, asm, 0644); err != nil {
		t.Fatal(err)
	}
	const main = `__thread int ext = 9;
extern int get(void);
int main(void) { return get() != 9; }
`
	if err := os.WriteFile(mainPath, []byte(main), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cc", "-o", exePath, asmPath, mainPath).CombinedOutput(); err != nil {
		t.Fatalf("link: %v\n%s\n%s", err, out, asm)
	}
	if out, err := exec.Command(exePath).CombinedOutput(); err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
}
