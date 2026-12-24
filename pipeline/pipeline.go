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
	// DisableVerification skips structural and SSA verification between
	// stages. Verification is enabled by default.
	DisableVerification bool
	// Debug, when non-nil, receives the IR after each pipeline stage. It is
	// intended for diagnostics and should not retain or mutate the function.
	Debug func(stage string, f *ir.Function)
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
	// Let targets pre-register all definitions so code can use direct
	// relocations for local symbols even when they are emitted later.
	if definer, ok := target.(arch.SymbolDefiner); ok {
		for _, d := range data {
			definer.DefineSymbol(d.Label, d.Exported)
		}
		for _, f := range funcs {
			definer.DefineSymbol(f.Name, f.Exported)
		}
	}
	for _, d := range data {
		target.EmitData(d)
	}
	for _, f := range funcs {
		if err := CompileFunctionWithOptions(f, target, opts); err != nil {
			return err
		}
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
func CompileFunction(f *ir.Function, target arch.Target) error {
	return CompileFunctionWithOptions(f, target, Options{})
}

// CompileFunctionWithOptions is CompileFunction with explicit pipeline options.
func CompileFunctionWithOptions(f *ir.Function, target arch.Target, opts Options) error {
	analysis.Prepare(f)
	ssa := analysis.IsSSA(f)
	if !ssa {
		opt.SplitBlockLocalDefs(f)
		ssa = analysis.IsSSA(f)
		if !ssa && !hasPhis(f) {
			// Cross-block redefinitions cannot be fixed by block-local
			// splitting. With no pre-existing phis, full SSA construction
			// is safe and avoids treating multiple definitions as one
			// value. Inputs that already contain phis keep the legacy
			// partial-SSA path.
			analysis.SSA(f)
			ssa = true
		}
		debugStage(opts, "SSA construction", f)
	}
	if err := verify("prepare", f, ssa, opts); err != nil {
		return err
	}
	debugStage(opts, "prepare", f)

	if !opts.DisableOptimizations {
		target.Simplify(f)
		if err := verifyStructure("simplify", f, opts); err != nil {
			return err
		}
		debugStage(opts, "simplify", f)
		opt.SCCP(f)
		if err := verifyStructure("SCCP", f, opts); err != nil {
			return err
		}
		debugStage(opts, "SCCP", f)
		memoryChanged := opt.LowerBlits(f)
		if err := verifyStructure("blit lowering", f, opts); err != nil {
			return err
		}
		debugStage(opts, "blit lowering", f)
		if opt.FoldConstantMemory(f) {
			memoryChanged = true
		}
		if err := verifyStructure("constant memory", f, opts); err != nil {
			return err
		}
		debugStage(opts, "constant memory", f)
		if memoryChanged {
			// Memory folding exposes new integer constants and branches.
			opt.SCCP(f)
			if err := verifyStructure("SCCP after memory folding", f, opts); err != nil {
				return err
			}
			debugStage(opts, "SCCP after memory folding", f)
		}
		opt.GVN(f)
		if err := verifyStructure("GVN", f, opts); err != nil {
			return err
		}
		debugStage(opts, "GVN", f)
		opt.LICM(f)
		if err := verifyStructure("LICM", f, opts); err != nil {
			return err
		}
		debugStage(opts, "LICM", f)
		opt.MemoryOpt(f)
		if err := verifyStructure("memory optimization", f, opts); err != nil {
			return err
		}
		debugStage(opts, "memory optimization", f)
		if opt.PromoteAllocs(f) {
			if err := verify("stack promotion", f, ssa, opts); err != nil {
				return err
			}
		} else if err := verifyStructure("stack promotion", f, opts); err != nil {
			return err
		}
		debugStage(opts, "stack promotion", f)
		opt.DCE(f)
		if err := verifyStructure("DCE", f, opts); err != nil {
			return err
		}
		debugStage(opts, "DCE", f)
		opt.CopyProp(f)
		if err := verify("copy propagation", f, ssa, opts); err != nil {
			return err
		}
		debugStage(opts, "copy propagation", f)
	}

	// Phi elimination is part of lowering, not an optional optimization.
	opt.PhiElim(f)
	if err := verify("phi elimination", f, false, opts); err != nil {
		return err
	}
	debugStage(opts, "phi elimination", f)
	codegen.Spill(f, target)
	if err := verify("spilling", f, false, opts); err != nil {
		return err
	}
	debugStage(opts, "spilling", f)
	target.ABI0(f)
	if err := verify("ABI lowering", f, false, opts); err != nil {
		return err
	}
	debugStage(opts, "ABI lowering", f)
	// ABI lowering can materialize parameter copies whose values are never
	// used. Remove them before register allocation so they cannot clobber
	// live argument registers.
	opt.DCE(f)
	debugStage(opts, "post-ABI DCE", f)
	for attempt := 0; ; attempt++ {
		ok, spill := codegen.NewRegAllocator(f, target).TryAllocate()
		if ok {
			break
		}
		if len(spill) == 0 || attempt >= 31 {
			return fmt.Errorf("register allocation failed for %s", f.Name)
		}
		codegen.SpillAdditional(f, target, spill)
	}
	if err := verify("register allocation", f, false, opts); err != nil {
		return err
	}
	debugStage(opts, "register allocation", f)
	// Register allocation can turn copy-only blocks into empty blocks. Remove
	// that scaffolding before the emitter chooses its fallthrough layout.
	opt.SimplifyCFG(f)
	if err := verify("post-allocation CFG simplification", f, false, opts); err != nil {
		return err
	}
	debugStage(opts, "post-allocation CFG simplification", f)
	return nil
}

// hasPhis reports whether the function already contains phi nodes. Full SSA
// construction is currently only applied to phi-free non-SSA input.
func hasPhis(f *ir.Function) bool {
	for _, b := range f.Blocks {
		if len(b.Phis) > 0 {
			return true
		}
	}
	return false
}

func debugStage(opts Options, stage string, f *ir.Function) {
	if opts.Debug != nil {
		opts.Debug(stage, f)
	}
}

func verifyStructure(stage string, f *ir.Function, opts Options) error {
	if opts.DisableVerification {
		return nil
	}
	if err := analysis.Verify(f, false); err != nil {
		return fmt.Errorf("verify after %s: %w", stage, err)
	}
	return nil
}

func verify(stage string, f *ir.Function, ssa bool, opts Options) error {
	if opts.DisableVerification {
		return nil
	}
	if err := analysis.Verify(f, ssa); err != nil {
		if ssa {
			return fmt.Errorf("verify SSA after %s: %w", stage, err)
		}
		return fmt.Errorf("verify after %s: %w", stage, err)
	}
	return nil
}
