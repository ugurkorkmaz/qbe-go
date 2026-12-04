// Package pipeline contains the backend pipeline shared by the CLI, tests,
// benchmarks, and language frontends.
//
// The target's output writer must be configured before calling Compile or
// CompileSSA. The pipeline emits data first, then lowers and emits every
// function.
package pipeline

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/arch"
	"github.com/ugurkorkmaz/qbe-go/codegen"
	"github.com/ugurkorkmaz/qbe-go/ir"
	"github.com/ugurkorkmaz/qbe-go/opt"
	"github.com/ugurkorkmaz/qbe-go/parser"
)

// Options controls optional pipeline stages.
type Options struct {
	// DisableOptimizations skips target peepholes and the generic optimizer.
	// Phi elimination and all mandatory lowering stages still run.
	DisableOptimizations bool
}

// CompileSSA parses QBE SSA source and emits it through target.
//
// The caller must set target's output writer (for ARM64, target.Out).
func CompileSSA(source []byte, target arch.Target) error {
	return CompileSSAWithOptions(source, target, Options{})
}

// CompileSSAWithOptions is CompileSSA with explicit pipeline options.
func CompileSSAWithOptions(source []byte, target arch.Target, opts Options) error {
	p := parser.NewParser(string(source))
	funcs := p.Parse()
	if err := p.Err(); err != nil {
		return fmt.Errorf("parse: %w", err)
	}
	data := p.GetData()
	if len(funcs) == 0 && len(data) == 0 {
		return fmt.Errorf("no functions or data found in input")
	}
	return CompileWithOptions(funcs, data, p.GetGlobals(), target, opts)
}

// Compile emits data and runs every function through the lowering pipeline.
func Compile(funcs []*ir.Function, data []*ir.Data, globals []string, target arch.Target) error {
	return CompileWithOptions(funcs, data, globals, target, Options{})
}

// CompileWithOptions is Compile with explicit pipeline options.
func CompileWithOptions(funcs []*ir.Function, data []*ir.Data, globals []string, target arch.Target, opts Options) error {
	for _, d := range data {
		target.EmitData(d)
	}
	for _, f := range funcs {
		CompileFunctionWithOptions(f, target, opts)
		if err := target.Emit(f, globals); err != nil {
			return fmt.Errorf("emit %s: %w", f.Name, err)
		}
	}
	return nil
}

// CompileFunction prepares one function and applies the full backend pipeline.
//
// The function must already be in SSA form. Parsed .ssa input is already SSA;
// builder-created IR should be passed through analysis.SSA first.
func CompileFunction(f *ir.Function, target arch.Target) {
	CompileFunctionWithOptions(f, target, Options{})
}

// CompileFunctionWithOptions is CompileFunction with explicit pipeline options.
func CompileFunctionWithOptions(f *ir.Function, target arch.Target, opts Options) {
	analysis.Prepare(f)
	if !opts.DisableOptimizations {
		target.Simplify(f)
		opt.GVN(f)
		opt.DCE(f)
		opt.CopyProp(f)
	}
	// Phi elimination is part of lowering, not an optional optimization.
	opt.PhiElim(f)
	codegen.Spill(f, target)
	target.ABI0(f)
	codegen.NewRegAllocator(f, target).Allocate()
}
