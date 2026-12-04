// Package harness compiles already-generated QBE SSA through the full backend.
//
// It is shared by the test-only frontend tests and the bfc command so both use
// exactly the same pipeline as the CLI.
package harness

import (
	"bytes"
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/codegen"
	"github.com/ugurkorkmaz/qbe-go/opt"
	"github.com/ugurkorkmaz/qbe-go/parser"
)

// CompileSSA parses QBE SSA and emits ARM64 Apple assembly.
func CompileSSA(ssa []byte) ([]byte, error) {
	p := parser.NewParser(string(ssa))
	funcs := p.Parse()
	if err := p.Err(); err != nil {
		return nil, fmt.Errorf("parse generated SSA: %w", err)
	}

	target := &arm64.ARM64Target{Apple: true}
	var out bytes.Buffer
	target.Out = &out
	globals := p.GetGlobals()

	for _, d := range p.GetData() {
		target.EmitData(d)
	}
	for _, f := range funcs {
		analysis.Prepare(f)
		target.Simplify(f)
		opt.GVN(f)
		opt.DCE(f)
		opt.CopyProp(f)
		opt.PhiElim(f)
		codegen.Spill(f, target)
		target.ABI0(f)
		codegen.NewRegAllocator(f, target).Allocate()
		if err := target.Emit(f, globals); err != nil {
			return nil, fmt.Errorf("emit generated SSA: %w", err)
		}
	}
	return out.Bytes(), nil
}
