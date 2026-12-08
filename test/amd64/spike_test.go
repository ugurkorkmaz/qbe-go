//go:build linux && amd64

package amd64_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/ugurkorkmaz/qbe-go/arch/amd64"
	"github.com/ugurkorkmaz/qbe-go/pipeline"
)

func compileSSA(t *testing.T, src string) []byte {
	t.Helper()
	var asm bytes.Buffer
	target := &amd64.AMD64Target{Out: &asm}
	if err := pipeline.CompileSSA([]byte(src), target); err != nil {
		t.Fatalf("compile: %v\n%s", err, asm.String())
	}
	return asm.Bytes()
}

func runSSA(t *testing.T, src string) int {
	t.Helper()
	asm := compileSSA(t, src)
	dir := t.TempDir()
	asmPath := filepath.Join(dir, "out.s")
	exePath := filepath.Join(dir, "out")
	if err := os.WriteFile(asmPath, asm, 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cc", "-o", exePath, asmPath).CombinedOutput(); err != nil {
		t.Fatalf("assemble/link: %v\n%s\n%s", err, out, asm)
	}
	cmd := exec.Command(exePath)
	if err := cmd.Run(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			return exit.ExitCode()
		}
		t.Fatal(err)
	}
	return 0
}

func TestScalarConstant(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler available")
	}
	const src = `export function w $main() {
@start
	%x =w add 1, 2
	ret %x
}
`
	if code := runSSA(t, src); code != 3 {
		t.Fatalf("expected exit 3, got %d", code)
	}
}

func TestScalarCall(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler available")
	}
	const src = `function w $add(w %a, w %b) {
@start
	%r =w add %a, %b
	ret %r
}
export function w $main() {
@start
	%r =w call $add(w 2, w 3)
	ret %r
}
`
	if code := runSSA(t, src); code != 5 {
		t.Fatalf("expected exit 5, got %d", code)
	}
}

func TestScalarLoop(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler available")
	}
	const src = `export function w $main() {
@start
	%i =w add 1, 1
	jmp @loop
@loop
	%i =w add %i, 1
	%c =w csltw %i, 5
	jnz %c, @loop, @done
@done
	ret %i
}
`
	if code := runSSA(t, src); code != 5 {
		t.Fatalf("expected exit 5, got %d", code)
	}
}

func TestStackArguments(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler available")
	}
	const src = `function w $sum8(w %a, w %b, w %c, w %d,
                       w %e, w %f, w %g, w %h) {
@start
	%s0 =w add %a, %b
	%s1 =w add %s0, %c
	%s2 =w add %s1, %d
	%s3 =w add %s2, %e
	%s4 =w add %s3, %f
	%s5 =w add %s4, %g
	%s6 =w add %s5, %h
	ret %s6
}
export function w $main() {
@start
	%r =w call $sum8(w 1, w 2, w 3, w 4, w 5, w 6, w 7, w 8)
	ret %r
}
`
	if code := runSSA(t, src); code != 36 {
		t.Fatalf("expected exit 36, got %d", code)
	}
}

func TestFloatComparisons(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler available")
	}
	const src = `function w $lt(d %x, d %y) {
@start
	%r =w cltd %x, %y
	ret %r
}
function w $le(d %x, d %y) {
@start
	%r =w cled %x, %y
	ret %r
}
function w $gt(d %x, d %y) {
@start
	%r =w cgtd %x, %y
	ret %r
}
function w $ge(d %x, d %y) {
@start
	%r =w cged %x, %y
	ret %r
}
function w $eq(d %x, d %y) {
@start
	%r =w ceqd %x, %y
	ret %r
}
function w $ne(d %x, d %y) {
@start
	%r =w cned %x, %y
	ret %r
}
function w $o(d %x, d %y) {
@start
	%r =w cod %x, %y
	ret %r
}
function w $uo(d %x, d %y) {
@start
	%r =w cuod %x, %y
	ret %r
}
function w $cle1(d %x) {
@start
	%r =w cled %x, d_1
	ret %r
}
export function w $main() {
@start
	%nan =d copy d_NaN
	%one =d copy d_1
	%half =d copy d_0.5
	%r0 =w call $lt(d %nan, d %one)
	%r1 =w call $le(d %nan, d %one)
	%r2 =w call $gt(d %nan, d %one)
	%r3 =w call $ge(d %nan, d %one)
	%r4 =w call $eq(d %nan, d %nan)
	%r5 =w call $ne(d %nan, d %nan)
	%r6 =w call $o(d %nan, d %one)
	%r7 =w call $uo(d %nan, d %one)
	%r8 =w call $cle1(d %half)
	%s0 =w add %r0, %r1
	%s1 =w add %s0, %r2
	%s2 =w add %s1, %r3
	%s3 =w add %s2, %r4
	%s4 =w add %s3, %r5
	%s5 =w add %s4, %r6
	%s6 =w add %s5, %r7
	%s7 =w add %s6, %r8
	ret %s7
}
`
	// Only ne(NaN, NaN), uo(NaN, 1), and cle1(0.5) are true.
	if code := runSSA(t, src); code != 3 {
		t.Fatalf("expected exit 3, got %d", code)
	}
}

func TestAggregateReturnAndParam(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler available")
	}
	const src = `type :pair = { w, w }
type :fs = { s, s }
function :pair $mkpair(w %a, w %b) {
@start
	%p =l alloc8 8
	storew %a, %p
	%p4 =l add %p, 4
	storew %b, %p4
	ret %p
}
function w $pairsum(:pair %p) {
@start
	%a =w loadw %p
	%p4 =l add %p, 4
	%b =w loadw %p4
	%s =w add %a, %b
	ret %s
}
function :fs $mkfs(s %a, s %b) {
@start
	%p =l alloc8 8
	stores %a, %p
	%p4 =l add %p, 4
	stores %b, %p4
	ret %p
}
function w $fssum(:fs %p) {
@start
	%a =s loads %p
	%p4 =l add %p, 4
	%b =s loads %p4
	%s =s add %a, %b
	%r =w stosi %s
	ret %r
}
export function w $main() {
@start
	%p =:pair call $mkpair(w 20, w 22)
	%r0 =w call $pairsum(:pair %p)
	%fa =s copy s_1.5
	%fb =s copy s_2.5
	%q =:fs call $mkfs(s %fa, s %fb)
	%r1 =w call $fssum(:fs %q)
	%r =w add %r0, %r1
	ret %r
}
`
	if code := runSSA(t, src); code != 46 {
		t.Fatalf("expected exit 46, got %d", code)
	}
}

func TestVarargs(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler available")
	}
	const src = `function w $sum(w %n, ...) {
@start
	%vp =l alloc8 32
	vastart %vp
	%a =w vaarg %vp
	%b =w vaarg %vp
	%c =w vaarg %vp
	%s0 =w add %a, %b
	%s1 =w add %s0, %c
	%s2 =w add %s1, %n
	ret %s2
}
function w $dsum(w %n, ...) {
@start
	%vp =l alloc8 32
	vastart %vp
	%a =d vaarg %vp
	%b =d vaarg %vp
	%s =d add %a, %b
	%r =w dtosi %s
	ret %r
}
export function w $main() {
@start
	%r0 =w call $sum(w 7, ... w 10, w 12, w 13)
	%da =d copy d_1.5
	%db =d copy d_2.5
	%r1 =w call $dsum(w 1, ... d %da, d %db)
	%r =w add %r0, %r1
	ret %r
}
`
	if code := runSSA(t, src); code != 46 {
		t.Fatalf("expected exit 46, got %d", code)
	}
}

func TestDynamicAlloc(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler available")
	}
	const src = `export function w $main() {
@start
	%n =l copy 16
	%p =l alloc8 %n
	storew 41, %p
	%p4 =l add %p, 4
	storew 1, %p4
	%a =w load %p
	%b =w load %p4
	%r =w add %a, %b
	ret %r
}
`
	if code := runSSA(t, src); code != 42 {
		t.Fatalf("expected exit 42, got %d", code)
	}
}

func TestTLS(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler available")
	}
	const src = `thread data $x = { w 41 }
export function w $main() {
@start
	%a =l add thread $x, 0
	%v =w load %a
	%v1 =w add %v, 1
	storew %v1, thread $x
	%r =w loadw thread $x
	ret %r
}
`
	if code := runSSA(t, src); code != 42 {
		t.Fatalf("expected exit 42, got %d", code)
	}
}

func TestSharedLibraryPIC(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler available")
	}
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
	asm := compileSSA(t, src)
	dir := t.TempDir()
	asmPath := filepath.Join(dir, "lib.s")
	mainPath := filepath.Join(dir, "main.c")
	libPath := filepath.Join(dir, "libqbe.so")
	exePath := filepath.Join(dir, "app")
	if err := os.WriteFile(asmPath, asm, 0644); err != nil {
		t.Fatal(err)
	}
	main := `#include <stdio.h>
extern int value(void);
extern const char *addr(void);
int main(void) { printf("%d %s\n", value(), addr()); return 0; }
`
	if err := os.WriteFile(mainPath, []byte(main), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cc", "-shared", "-fPIC", "-o", libPath, asmPath).CombinedOutput(); err != nil {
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

func TestExternalTLS(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler available")
	}
	const src = `export function w $get() {
@start
	%p =l add thread $ext, 0
	%v =w load %p
	ret %v
}
`
	asm := compileSSA(t, src)
	dir := t.TempDir()
	asmPath := filepath.Join(dir, "out.s")
	mainPath := filepath.Join(dir, "main.c")
	exePath := filepath.Join(dir, "app")
	if err := os.WriteFile(asmPath, asm, 0644); err != nil {
		t.Fatal(err)
	}
	main := `__thread int ext = 9;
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

func TestScalarMemory(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler available")
	}
	const src = `export function w $main() {
@start
	%p =l alloc8 8
	storew 7, %p
	%v =w load %p
	ret %v
}
`
	if code := runSSA(t, src); code != 7 {
		t.Fatalf("expected exit 7, got %d", code)
	}
}
