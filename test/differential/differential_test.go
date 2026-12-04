//go:build darwin && arm64

package differential_test

import (
	"os"
	"testing"

	"github.com/ugurkorkmaz/qbe-go/pipeline"
	"github.com/ugurkorkmaz/qbe-go/test/harness"
	"github.com/ugurkorkmaz/qbe-go/test/semantic"
)

const seed = 20261204

func TestDifferentialCompile(t *testing.T) {
	harness.RequireCC(t)
	for _, tc := range semantic.Generate(seed) {
		t.Run(tc.Name, func(t *testing.T) {
			optimized := harness.CompileSSA(t, tc.SSA)
			baseline := harness.CompileSSAWithOptions(t, tc.SSA, pipeline.Options{
				DisableOptimizations: true,
			})
			harness.Assemble(t, optimized)
			harness.Assemble(t, baseline)
		})
	}
}

func TestDifferentialRuntime(t *testing.T) {
	if os.Getenv("QBE_RUNTIME") != "1" {
		t.Skip("set QBE_RUNTIME=1 to execute generated binaries")
	}
	harness.RequireCC(t)
	for _, tc := range semantic.Generate(seed) {
		t.Run(tc.Name, func(t *testing.T) {
			optimizedASM := harness.CompileSSA(t, tc.SSA)
			baselineASM := harness.CompileSSAWithOptions(t, tc.SSA, pipeline.Options{
				DisableOptimizations: true,
			})

			_, optimizedCode := harness.Run(t, optimizedASM, "")
			_, baselineCode := harness.Run(t, baselineASM, "")

			if optimizedCode != baselineCode {
				t.Fatalf("optimized/baseline mismatch: optimized=%d baseline=%d\n%s",
					optimizedCode, baselineCode, tc.SSA)
			}
			if optimizedCode != int(tc.Want) {
				t.Fatalf("optimized result mismatch: want=%d got=%d\n%s",
					tc.Want, optimizedCode, tc.SSA)
			}
		})
	}
}
