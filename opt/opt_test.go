package opt_test

import (
	"testing"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/builder"
	"github.com/ugurkorkmaz/qbe-go/ir"
	"github.com/ugurkorkmaz/qbe-go/opt"
)

// TestFold checks constant folding for the basic integer operations.
func TestFold(t *testing.T) {
	tests := []struct {
		op       ir.Opcode
		cls      ir.Class
		l, r     uint64
		expected uint64
		ok       bool
	}{
		{ir.Oadd, ir.Kw, 10, 20, 30, true},
		{ir.Osub, ir.Kw, 50, 10, 40, true},
		{ir.Omul, ir.Kw, 6, 7, 42, true},
		{ir.Odiv, ir.Kw, 100, 10, 10, true},
		{ir.Oand, ir.Kw, 0xF0, 0x0F, 0, true},
		{ir.Oor, ir.Kw, 0xF0, 0x0F, 0xFF, true},
	}

	f := &ir.Function{}
	for _, tc := range tests {
		res, ok := opt.Fold(f, tc.op, tc.cls, ir.Constant{Val: tc.l}, ir.Constant{Val: tc.r})
		if ok != tc.ok {
			t.Errorf("Fold(%v, %v, %v) ok mismatch: expected %v, got %v", tc.op, tc.l, tc.r, tc.ok, ok)
		}
		if ok && res.Val != tc.expected {
			t.Errorf("Fold(%v, %v, %v) value mismatch: expected %v, got %v", tc.op, tc.l, tc.r, tc.expected, res.Val)
		}
	}
}

// TestDCE checks that an unused pure instruction is removed while the value
// returned by the function is kept.
func TestDCE(t *testing.T) {
	b := builder.NewBuilder("dce")
	b.Block("start")

	// Dead variable
	_ = b.Add(ir.Kw, b.Con(1), b.Con(2))

	// Live variable
	v2 := b.Add(ir.Kw, b.Con(10), b.Con(20))
	b.Ret(ir.Kw, v2)

	f := b.Build()
	// Before DCE, we should have 2 adds
	if len(f.Blocks[0].Ins) != 2 {
		t.Errorf("Expected 2 instructions before DCE, got %d", len(f.Blocks[0].Ins))
	}

	opt.DCE(f)

	// After DCE, only 1 add should remain
	if len(f.Blocks[0].Ins) != 1 {
		t.Errorf("Expected 1 instruction after DCE, got %d", len(f.Blocks[0].Ins))
	}
}

func findBlock(f *ir.Function, name string) *ir.Block {
	for _, b := range f.Blocks {
		if b.Name == name {
			return b
		}
	}
	return nil
}

// DCE must keep cross-block definitions. SSA renaming creates new temporary
// IDs, so DCE has to use liveness recomputed after renaming.
func TestDCEKeepsCrossBlockDefinitions(t *testing.T) {
	b := builder.NewBuilder("dce_cross")
	start := b.Block("start")
	then := b.Block("then")
	els := b.Block("else")
	merge := b.Block("merge")

	b.SetBlock(start)
	p := b.Param(ir.Kw, "a")
	b.Jnz(p, then, els)

	b.SetBlock(then)
	tv := b.Tmp("t", ir.Kw)
	b.Ins(ir.Oadd, ir.Kw, tv, p, ir.NewInt(1), ir.Undef)
	b.Jmp(merge)

	b.SetBlock(els)
	b.Ret(ir.Kw, ir.NewInt(2))

	b.SetBlock(merge)
	b.Ret(ir.Kw, tv)

	f := b.Build()
	analysis.SSA(f)
	opt.DCE(f)

	if got := findBlock(f, "then"); got == nil || len(got.Ins) != 1 {
		t.Fatalf("DCE removed the live definition in @then: %+v", got)
	}
}

// TestGVNRemovesRedundantExpression checks that two identical arithmetic
// expressions are reduced to one.
func TestGVNRemovesRedundantExpression(t *testing.T) {
	b := builder.NewBuilder("gvn")
	b.Block("start")
	x := b.Param(ir.Kw, "x")
	y := b.Param(ir.Kw, "y")
	_ = b.Add(ir.Kw, x, y)
	second := b.Add(ir.Kw, x, y)
	b.Ret(ir.Kw, second)

	f := b.Build()
	analysis.SSA(f)
	opt.GVN(f)
	opt.DCE(f)

	adds := 0
	for _, blk := range f.Blocks {
		for _, ins := range blk.Ins {
			if ins.Op == ir.Oadd {
				adds++
			}
		}
	}
	if adds != 1 {
		t.Fatalf("expected one add after GVN, got %d", adds)
	}
}

// TestGVNDoesNotCSEAcrossStore makes sure GVN does not merge two loads around
// a store. Without alias analysis, the second load may observe a new value.
func TestGVNDoesNotCSEAcrossStore(t *testing.T) {
	b := builder.NewBuilder("gvn_load")
	b.Block("start")
	p := b.Param(ir.Kl, "p")
	first := b.Load(ir.Kw, p)
	b.Ins(ir.Ostorew, ir.Kw, ir.Undef, ir.NewInt(7), p, ir.Undef)
	second := b.Load(ir.Kw, p)
	b.Ret(ir.Kw, b.Add(ir.Kw, first, second))

	f := b.Build()
	analysis.SSA(f)
	opt.GVN(f)

	loads := 0
	for _, blk := range f.Blocks {
		for _, ins := range blk.Ins {
			if ins.Op == ir.Oload {
				loads++
			}
		}
	}
	if loads != 2 {
		t.Fatalf("expected both loads to survive, got %d", loads)
	}
}

func TestPhiElimParallelCopies(t *testing.T) {
	b := builder.NewBuilder("swap")
	start := b.Block("start")
	left := b.Block("left")
	right := b.Block("right")
	merge := b.Block("merge")

	b.SetBlock(start)
	p := b.Param(ir.Kw, "p")
	b.Jnz(p, left, right)

	b.SetBlock(left)
	lv := b.Copy(ir.Kw, p)
	b.Jmp(merge)

	b.SetBlock(right)
	rv := b.Copy(ir.Kw, p)
	b.Jmp(merge)

	b.SetBlock(merge)
	lo := b.Tmp("lo", ir.Kw)
	hi := b.Tmp("hi", ir.Kw)
	merge.Phis = []*ir.Phi{
		{To: lo, Cls: ir.Kw, Args: []ir.Ref{lv, rv}, Blks: []*ir.Block{left, right}},
		{To: hi, Cls: ir.Kw, Args: []ir.Ref{rv, lv}, Blks: []*ir.Block{left, right}},
	}
	b.Ret(ir.Kw, lo)

	f := b.Build()
	opt.PhiElim(f)

	// Both sources are read before either destination is written. This is
	// what makes swap-style phi copies safe.
	for _, pred := range []*ir.Block{left, right} {
		var destsSeen int
		for _, ins := range pred.Ins {
			if ins.Op != ir.Ocopy {
				continue
			}
			if ins.To == lo || ins.To == hi {
				destsSeen++
				if destsSeen > 0 && ins.Arg[0].IsTmp() {
					// Destination copies must read the fresh temporary, not
					// one of the original values.
					if ins.Arg[0] == lv || ins.Arg[0] == rv {
						t.Fatalf("destination copy in @%s reads an original source: %+v", pred.Name, ins)
					}
				}
			}
		}
		if destsSeen != 2 {
			t.Fatalf("expected 2 destination copies in @%s, got %d", pred.Name, destsSeen)
		}
	}
}
