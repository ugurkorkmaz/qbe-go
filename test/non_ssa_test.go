//go:build arm64

package test

import (
	"os"
	"testing"

	"github.com/ugurkorkmaz/qbe-go/test/harness"
)

// Regression test for phi-free non-SSA input with cross-block redefinitions.
// The pipeline must construct real SSA before optimization and register
// allocation; otherwise the loop pointer/value is treated as one live value.
func TestNonSSACrossBlock(t *testing.T) {
	harness.RequireCC(t)

	const src = `export function w $main() {
@start
	%x =w add 1, 1
	jmp @loop
@loop
	%x =w add %x, 1
	%c =w csltw %x, 10
	jnz %c, @loop, @done
@done
	ret %x
}
`
	asm := harness.CompileSSA(t, []byte(src))
	harness.Assemble(t, asm)
	if os.Getenv("QBE_RUNTIME") != "1" {
		return
	}
	if _, code := harness.Run(t, asm, ""); code != 10 {
		t.Fatalf("expected exit code 10, got %d", code)
	}
}
