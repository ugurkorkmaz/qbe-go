//go:build darwin && arm64

package regalloc_test

import (
	"os"
	"testing"

	"github.com/ugurkorkmaz/qbe-go/test/harness"
	"github.com/ugurkorkmaz/qbe-go/test/regalloc"
)

const seed = 20261204

func TestRegallocCompile(t *testing.T) {
	harness.RequireCC(t)
	for _, tc := range regalloc.Generate(seed) {
		t.Run(tc.Name, func(t *testing.T) {
			asm := harness.CompileSSA(t, tc.SSA)
			harness.Assemble(t, asm)
		})
	}
}

func TestRegallocRuntime(t *testing.T) {
	if os.Getenv("QBE_RUNTIME") != "1" {
		t.Skip("set QBE_RUNTIME=1 to execute generated binaries")
	}
	harness.RequireCC(t)
	for _, tc := range regalloc.Generate(seed) {
		t.Run(tc.Name, func(t *testing.T) {
			asm := harness.CompileSSA(t, tc.SSA)
			_, got := harness.Run(t, asm, "")
			if got != int(tc.Want) {
				t.Fatalf("exit code mismatch: want %d, got %d\n%s", tc.Want, got, tc.SSA)
			}
		})
	}
}
