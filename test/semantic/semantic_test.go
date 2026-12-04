//go:build darwin && arm64

package semantic_test

import (
	"os"
	"testing"

	"github.com/ugurkorkmaz/qbe-go/test/harness"
	"github.com/ugurkorkmaz/qbe-go/test/semantic"
)

const seed = 20261204

func TestSemanticCompile(t *testing.T) {
	harness.RequireCC(t)
	for _, tc := range semantic.Generate(seed) {
		t.Run(tc.Name, func(t *testing.T) {
			asm := harness.CompileSSA(t, tc.SSA)
			harness.Assemble(t, asm)
		})
	}
}

func TestSemanticRuntime(t *testing.T) {
	if os.Getenv("QBE_RUNTIME") != "1" {
		t.Skip("set QBE_RUNTIME=1 to execute generated binaries")
	}
	harness.RequireCC(t)
	for _, tc := range semantic.Generate(seed) {
		t.Run(tc.Name, func(t *testing.T) {
			asm := harness.CompileSSA(t, tc.SSA)
			_, got := harness.Run(t, asm, "")
			if got != int(tc.Want) {
				t.Fatalf("exit code mismatch: want %d, got %d\n%s", tc.Want, got, tc.SSA)
			}
		})
	}
}
