//go:build linux

package cproc_test

import (
	"os"
	"testing"

	"github.com/ugurkorkmaz/qbe-go/test/harness"
)

// riscv64SmokeSSA is a hand-written QBE fixture for the staged RV64 backend.
// It covers only what that backend supports today: scalar integer arguments
// and returns, direct calls, integer arithmetic, and a conditional branch.
// It is deliberately not a cproc fixture; cproc coverage for RV64 is not
// claimed.
//
// Expected exit code: smoke_pick(42) = 42*3 = 126, smoke_pick(0) = 7, and
// 126 + 7 = 133.
const riscv64SmokeSSA = `
function w $smoke_add(w %a, w %b) {
@start
	%c =w add %a, %b
	ret %c
}

function w $smoke_pick(w %x) {
@start
	%z =w ceqw %x, 0
	jnz %z, @zero, @nonzero
@zero
	ret 7
@nonzero
	%r =w mul %x, 3
	ret %r
}

export function w $main() {
@start
	%s =w call $smoke_add(w 20, w 22)
	%p =w call $smoke_pick(w %s)
	%q =w call $smoke_pick(w 0)
	%t =w add %p, %q
	ret %t
}
`

// TestRiscv64Smoke is the staged RV64 gate. It compiles riscv64SmokeSSA with
// the real pipeline, assembles and links it with the riscv64 cross toolchain,
// and runs it under qemu-riscv64.
//
// It runs only when QBE_TARGET=riscv64_linux, so amd64 and arm64 test runs
// skip it. The RISC-V CI job sets that variable and runs only this test.
func TestRiscv64Smoke(t *testing.T) {
	if os.Getenv("QBE_TARGET") != "riscv64_linux" {
		t.Skip("set QBE_TARGET=riscv64_linux to run the RV64 smoke test")
	}
	asm := harness.CompileSSA(t, []byte(riscv64SmokeSSA))
	got, code := harness.Run(t, asm, "")
	if code != 133 {
		t.Fatalf("exit code = %d, want 133\n%s", code, got)
	}
	if got != "" {
		t.Fatalf("unexpected output:\n%s", got)
	}
}
