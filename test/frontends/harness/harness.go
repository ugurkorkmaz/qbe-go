// Package harness compiles already-generated QBE SSA through the full backend.
//
// It is shared by the test-only frontend tests and the bfc command so both use
// exactly the same pipeline as the CLI.
package harness

import (
	"bytes"
	"os"
	"runtime"

	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/pipeline"
)

// CompileSSA parses QBE SSA and emits assembly for the host ABI. QBE_TARGET
// can override the choice, matching the main integration harness.
func CompileSSA(ssa []byte) ([]byte, error) {
	apple := runtime.GOOS == "darwin"
	switch os.Getenv("QBE_TARGET") {
	case "arm64_apple":
		apple = true
	case "arm64", "arm64_linux":
		apple = false
	}
	target := &arm64.ARM64Target{Apple: apple}
	var out bytes.Buffer
	target.Out = &out
	if err := pipeline.CompileSSA(ssa, target); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
