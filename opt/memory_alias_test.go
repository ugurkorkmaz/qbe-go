package opt_test

import (
	"testing"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/builder"
	"github.com/ugurkorkmaz/qbe-go/ir"
	"github.com/ugurkorkmaz/qbe-go/opt"
)

// TestMemoryForwardParameterPointer checks that a pointer parameter is a
// usable alias root for block-local store-to-load forwarding.
func TestMemoryForwardParameterPointer(t *testing.T) {
	b := builder.NewBuilder("param_forward")
	b.Block("start")
	p := b.Param(ir.Kl, "p")
	b.Ins(ir.Ostorew, ir.Kw, ir.Undef, b.Con(7), p, ir.Undef)
	v := b.Load(ir.Kw, p)
	b.Ret(ir.Kw, v)

	f := b.Build()
	analysis.SSA(f)
	opt.MemoryOpt(f)

	if countOps(f, ir.Oload) != 0 {
		t.Fatal("expected the load through the parameter to be forwarded")
	}
	if countOps(f, ir.Ocopy) != 1 {
		t.Fatalf("expected one forwarded copy, got %d", countOps(f, ir.Ocopy))
	}
}

// TestMemoryAliasingParameterInvalidates checks that a store through a
// different pointer parameter prevents forwarding because parameters may
// alias.
func TestMemoryAliasingParameterInvalidates(t *testing.T) {
	b := builder.NewBuilder("param_alias")
	b.Block("start")
	p := b.Param(ir.Kl, "p")
	q := b.Param(ir.Kl, "q")
	b.Ins(ir.Ostorew, ir.Kw, ir.Undef, b.Con(7), p, ir.Undef)
	b.Ins(ir.Ostorew, ir.Kw, ir.Undef, b.Con(9), q, ir.Undef)
	v := b.Load(ir.Kw, p)
	b.Ret(ir.Kw, v)

	f := b.Build()
	analysis.SSA(f)
	opt.MemoryOpt(f)

	if countOps(f, ir.Oload) != 1 {
		t.Fatal("aliasing parameter store must keep the load")
	}
}
