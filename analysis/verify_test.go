package analysis_test

import (
	"testing"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/builder"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

func TestVerifyFunctionRejectsMissingEntry(t *testing.T) {
	if err := analysis.VerifyFunction(&ir.Function{}); err == nil {
		t.Fatal("expected an error for a function without an entry block")
	}
}

func TestVerifyFunctionAcceptsSimpleFunction(t *testing.T) {
	b := builder.NewBuilder("verify")
	b.Block("start")
	a := b.Param(ir.Kw, "a")
	b.Ret(ir.Kw, b.Add(ir.Kw, a, b.Con(1)))
	f := b.Build()
	analysis.SSA(f)
	if err := analysis.VerifyFunction(f); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyFunctionRejectsPhiArityMismatch(t *testing.T) {
	b := builder.NewBuilder("bad_phi")
	b.Block("start")
	to := b.Param(ir.Kw, "x")
	f := b.Build()
	f.Start.Phis = []*ir.Phi{{To: to, Cls: ir.Kw, Args: nil, Blks: nil}}
	if err := analysis.VerifyFunction(f); err == nil {
		t.Fatal("expected an error for a malformed phi")
	}
}

func TestIsSSADetectsRepeatedDefinitions(t *testing.T) {
	f := &ir.Function{Name: "multi", NTmp: 65, Temps: make([]ir.Temporary, 65)}
	b := &ir.Block{Name: "start"}
	tmp := ir.Ref{Kind: ir.RTmp, Val: 64}
	b.Ins = []ir.Instruction{
		{Op: ir.Oadd, Cls: ir.Kw, To: tmp, Arg: [3]ir.Ref{ir.NewInt(1), ir.NewInt(2), ir.Undef}},
		{Op: ir.Oadd, Cls: ir.Kw, To: tmp, Arg: [3]ir.Ref{ir.NewInt(3), ir.NewInt(4), ir.Undef}},
	}
	b.Jmp = ir.Jump{Type: ir.Jret}
	f.Blocks = []*ir.Block{b}
	f.Start = b
	if analysis.IsSSA(f) {
		t.Fatal("expected duplicate definitions to fail the SSA check")
	}
}
