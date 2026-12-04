// Package harness compiles already-generated QBE SSA through the full backend.
//
// It is shared by the test-only frontend tests and the bfc command so both use
// exactly the same pipeline as the CLI.
package harness

import (
	"bytes"

	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/pipeline"
)

// CompileSSA parses QBE SSA and emits ARM64 Apple assembly.
func CompileSSA(ssa []byte) ([]byte, error) {
	target := &arm64.ARM64Target{Apple: true}
	var out bytes.Buffer
	target.Out = &out
	if err := pipeline.CompileSSA(ssa, target); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
