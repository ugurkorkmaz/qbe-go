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
// TestFoldWordSemantics checks that word constants are interpreted as 32-bit
// values, including signed division, shifts, and comparisons.
func TestFoldWordSemantics(t *testing.T) {
	f := &ir.Function{}
	tests := []struct {
		op   ir.Opcode
		l, r uint64
		want uint32
	}{
		{ir.Osar, 2147483648, 31, 0xffffffff},
		{ir.Odiv, 4294967040, 8, 0xffffffe0},
		{ir.Orem, 4294967284, 7, 0xfffffffb},
		{ir.Oshr, 4294967296, 1, 0},
		{ir.Oudiv, 1, 4294967297, 1},
		{ir.Ourem, 4294967296, 7, 0},
	}
	for _, tc := range tests {
		got, ok := opt.Fold(f, tc.op, ir.Kw, ir.Constant{Val: tc.l}, ir.Constant{Val: tc.r})
		if !ok || uint32(got.Val) != tc.want {
			t.Errorf("Fold(%v, %#x, %#x) = %#x, %v; want %#x", tc.op, tc.l, tc.r, got.Val, ok, tc.want)
		}
	}
}

// TestMemoryForwardStoreToLoad checks forwarding of a same-width store into a
// following load.
func TestMemoryForwardStoreToLoad(t *testing.T) {
	b := builder.NewBuilder("forward")
	b.Block("start")
	p := b.Tmp("p", ir.Kl)
	b.Ins(ir.Oalloc8, ir.Kl, p, b.Con(16), ir.Undef, ir.Undef)
	b.Ins(ir.Ostorew, ir.Kw, ir.Undef, b.Con(7), p, ir.Undef)
	v := b.Load(ir.Kw, p)
	b.Ret(ir.Kw, v)

	f := b.Build()
	analysis.SSA(f)
	opt.MemoryOpt(f)

	loads, copies, forwarded := 0, 0, false
	for _, blk := range f.Blocks {
		for _, ins := range blk.Ins {
			switch ins.Op {
			case ir.Oload:
				loads++
			case ir.Ocopy:
				copies++
				if ins.Arg[0].Kind == ir.RCon && f.Constants[ins.Arg[0].Val].Val == 7 {
					forwarded = true
				}
			}
		}
	}
	_ = v
	if loads != 0 || copies != 1 || !forwarded {
		t.Fatalf("expected a single forwarded copy of 7, got %d loads, %d copies, forwarded=%v",
			loads, copies, forwarded)
	}
}

// TestMemoryDeadStore checks that an unobserved store overwritten by another
// store to the same location is removed.
func TestMemoryDeadStore(t *testing.T) {
	b := builder.NewBuilder("dead_store")
	b.Block("start")
	p := b.Tmp("p", ir.Kl)
	b.Ins(ir.Oalloc8, ir.Kl, p, b.Con(16), ir.Undef, ir.Undef)
	b.Ins(ir.Ostorew, ir.Kw, ir.Undef, b.Con(1), p, ir.Undef)
	b.Ins(ir.Ostorew, ir.Kw, ir.Undef, b.Con(2), p, ir.Undef)
	b.Ret(ir.Kw, b.Con(0))

	f := b.Build()
	analysis.SSA(f)
	opt.MemoryOpt(f)

	stores := 0
	for _, blk := range f.Blocks {
		for _, ins := range blk.Ins {
			if isStoreTest(ins.Op) {
				stores++
			}
		}
	}
	if stores != 1 {
		t.Fatalf("expected one live store, got %d", stores)
	}
}

// TestMemoryLoadPreventsDeadStore checks that a load observes a store before a
// later overwrite.
func TestMemoryLoadPreventsDeadStore(t *testing.T) {
	b := builder.NewBuilder("observed_store")
	b.Block("start")
	p := b.Tmp("p", ir.Kl)
	b.Ins(ir.Oalloc8, ir.Kl, p, b.Con(16), ir.Undef, ir.Undef)
	b.Ins(ir.Ostorew, ir.Kw, ir.Undef, b.Con(1), p, ir.Undef)
	v := b.Load(ir.Kw, p)
	b.Ins(ir.Ostorew, ir.Kw, ir.Undef, b.Con(2), p, ir.Undef)
	b.Ret(ir.Kw, v)

	f := b.Build()
	analysis.SSA(f)
	opt.MemoryOpt(f)

	stores := 0
	for _, blk := range f.Blocks {
		for _, ins := range blk.Ins {
			if isStoreTest(ins.Op) {
				stores++
			}
		}
	}
	if stores != 2 {
		t.Fatalf("expected both stores to survive, got %d", stores)
	}
}

func isStoreTest(op ir.Opcode) bool {
	switch op {
	case ir.Ostoreb, ir.Ostoreh, ir.Ostorew, ir.Ostorel, ir.Ostores, ir.Ostored:
		return true
	}
	return false
}

// TestGVNFieldSensitiveStore checks that a store to one field of an allocation
// does not invalidate a load from a disjoint field.
func TestGVNFieldSensitiveStore(t *testing.T) {
	b := builder.NewBuilder("field_alias")
	b.Block("start")
	p := b.Tmp("p", ir.Kl)
	b.Ins(ir.Oalloc8, ir.Kl, p, b.Con(16), ir.Undef, ir.Undef)
	q := b.Tmp("q", ir.Kl)
	b.Ins(ir.Oadd, ir.Kl, q, p, b.Con(4), ir.Undef)
	first := b.Load(ir.Kw, p)
	b.Ins(ir.Ostorew, ir.Kw, ir.Undef, b.Con(7), q, ir.Undef)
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
	if loads != 1 {
		t.Fatalf("expected disjoint field store to preserve load CSE, got %d loads", loads)
	}
}

// TestSCCPFoldsConstantChain checks constant propagation through arithmetic
// and a return value.
func TestSCCPFoldsConstantChain(t *testing.T) {
	b := builder.NewBuilder("sccp")
	b.Block("start")
	v := b.Add(ir.Kw, b.Con(2), b.Con(3))
	b.Ret(ir.Kw, b.Add(ir.Kw, v, b.Con(4)))

	f := b.Build()
	analysis.SSA(f)
	opt.SCCP(f)
	opt.DCE(f)

	ret := f.Start.Jmp.Arg
	if ret.Kind != ir.RCon || f.Constants[ret.Val].Val != 9 {
		t.Fatalf("expected return constant 9, got %v", ret)
	}
}

// TestSCCPTerminatesOnNonSSASelfUse checks that a temp redefined in terms of
// itself cannot make the lattice oscillate forever.
func TestSCCPTerminatesOnNonSSASelfUse(t *testing.T) {
	b := builder.NewBuilder("sccp_non_ssa")
	b.Block("start")
	x := b.Tmp("x", ir.Kw)
	b.Ins(ir.Ocopy, ir.Kw, x, b.Con(0), ir.Undef, ir.Undef)
	b.Ins(ir.Oadd, ir.Kw, x, x, b.Con(1), ir.Undef)
	b.Ret(ir.Kw, x)

	f := b.Build()
	opt.SCCP(f)
}

// TestSimplifyCFGBypassesEmptyJump checks removal of empty jump scaffolding.
func TestSimplifyCFGBypassesEmptyJump(t *testing.T) {
	b := builder.NewBuilder("cfg_simplify")
	start := b.Block("start")
	empty := b.Block("empty")
	done := b.Block("done")
	b.SetBlock(start)
	p := b.Param(ir.Kw, "p")
	b.Jnz(p, empty, done)
	b.SetBlock(empty)
	b.Jmp(done)
	b.SetBlock(done)
	b.Ret(ir.Kw, b.Con(0))

	f := b.Build()
	if !opt.SimplifyCFG(f) {
		t.Fatal("expected empty block to be removed")
	}
	for _, blk := range f.Blocks {
		if blk == empty {
			t.Fatal("empty jump block survived CFG simplification")
		}
	}
	if start.S1 != done && start.S2 != done {
		t.Fatal("predecessor was not retargeted to the final block")
	}
}

// TestSCCPFoldsConstantBranch checks branch folding and unreachable-block
// removal.
func TestSCCPFoldsConstantBranch(t *testing.T) {
	b := builder.NewBuilder("sccp_branch")
	start := b.Block("start")
	then := b.Block("then")
	els := b.Block("else")

	b.SetBlock(start)
	b.Jnz(b.Con(1), then, els)
	b.SetBlock(then)
	b.Ret(ir.Kw, b.Con(7))
	b.SetBlock(els)
	b.Ret(ir.Kw, b.Con(9))

	f := b.Build()
	analysis.SSA(f)
	opt.SCCP(f)

	if len(f.Blocks) != 2 {
		t.Fatalf("expected the unreachable branch block to be removed, got %d blocks", len(f.Blocks))
	}
	if f.Start.Jmp.Type != ir.Jjmp || f.Start.S1 != then || f.Start.S2 != nil {
		t.Fatalf("expected constant branch to fold to @then, got %+v", f.Start.Jmp)
	}
}

// TestGVNEmptyFunction checks that GVN tolerates a function with no blocks.
func TestGVNEmptyFunction(t *testing.T) {
	opt.GVN(&ir.Function{})
}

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

// TestGVNCSEStableLoad checks that two loads from the same stable address are
// merged when no clobbering operation appears between them.
func TestGVNCSEStableLoad(t *testing.T) {
	b := builder.NewBuilder("gvn_stable_load")
	b.Block("start")
	p := b.Param(ir.Kl, "p")
	first := b.Load(ir.Kw, p)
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
	if loads != 1 {
		t.Fatalf("expected one stable load after GVN, got %d", loads)
	}
}

// TestGVNDistinctAllocsDoNotAlias checks that a store through one allocation
// does not invalidate a load from a different allocation.
func TestGVNDistinctAllocsDoNotAlias(t *testing.T) {
	b := builder.NewBuilder("gvn_distinct_allocs")
	b.Block("start")
	a := b.Tmp("a", ir.Kl)
	c := b.Tmp("c", ir.Kl)
	b.Ins(ir.Oalloc8, ir.Kl, a, b.Con(16), ir.Undef, ir.Undef)
	b.Ins(ir.Oalloc8, ir.Kl, c, b.Con(16), ir.Undef, ir.Undef)
	first := b.Load(ir.Kw, a)
	b.Ins(ir.Ostorew, ir.Kw, ir.Undef, b.Con(7), c, ir.Undef)
	second := b.Load(ir.Kw, a)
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
	if loads != 1 {
		t.Fatalf("expected one load after non-aliasing store, got %d", loads)
	}
}

// TestGVNStoreSameAllocInvalidates checks that a store through an allocation
// invalidates a previously remembered load from that allocation.
func TestGVNStoreSameAllocInvalidates(t *testing.T) {
	b := builder.NewBuilder("gvn_same_alloc")
	b.Block("start")
	a := b.Tmp("a", ir.Kl)
	b.Ins(ir.Oalloc8, ir.Kl, a, b.Con(16), ir.Undef, ir.Undef)
	first := b.Load(ir.Kw, a)
	b.Ins(ir.Ostorew, ir.Kw, ir.Undef, b.Con(7), a, ir.Undef)
	second := b.Load(ir.Kw, a)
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
		t.Fatalf("expected both loads to survive after same-allocation store, got %d", loads)
	}
}

// TestGVNCrossBlockStableLoad checks available-load dataflow across a branch
// when no path stores to the loaded location.
func TestGVNCrossBlockStableLoad(t *testing.T) {
	b := builder.NewBuilder("gvn_cross_block")
	start := b.Block("start")
	then := b.Block("then")
	els := b.Block("else")
	merge := b.Block("merge")

	b.SetBlock(start)
	cond := b.Param(ir.Kw, "cond")
	p := b.Param(ir.Kl, "p")
	_ = b.Load(ir.Kw, p)
	b.Jnz(cond, then, els)

	b.SetBlock(then)
	b.Jmp(merge)

	b.SetBlock(els)
	b.Jmp(merge)

	b.SetBlock(merge)
	second := b.Load(ir.Kw, p)
	b.Ret(ir.Kw, second)

	f := b.Build()
	analysis.Prepare(f)
	opt.GVN(f)

	loads := 0
	for _, blk := range f.Blocks {
		for _, ins := range blk.Ins {
			if ins.Op == ir.Oload {
				loads++
			}
		}
	}
	if loads != 1 {
		t.Fatalf("expected cross-block load CSE, got %d loads", loads)
	}
}

// TestGVNMemoryIsBlockLocal checks that GVN does not carry load facts across
// a control-flow merge where a non-dominating path may have stored memory.
func TestGVNMemoryIsBlockLocal(t *testing.T) {
	b := builder.NewBuilder("gvn_mem_cfg")
	start := b.Block("start")
	then := b.Block("then")
	els := b.Block("else")
	merge := b.Block("merge")

	b.SetBlock(start)
	p := b.Param(ir.Kl, "p")
	first := b.Load(ir.Kw, p)
	b.Jnz(first, then, els)

	b.SetBlock(then)
	b.Ins(ir.Ostorew, ir.Kw, ir.Undef, b.Con(7), p, ir.Undef)
	b.Jmp(merge)

	b.SetBlock(els)
	b.Jmp(merge)

	b.SetBlock(merge)
	second := b.Load(ir.Kw, p)
	b.Ret(ir.Kw, second)

	f := b.Build()
	analysis.Prepare(f)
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
		t.Fatalf("expected block-local loads to survive, got %d", loads)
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

// TestCopyPropChains checks that ordinary copy chains and constant copies
// collapse, leaving uses pointing at the root value.
func TestCopyPropChains(t *testing.T) {
	b := builder.NewBuilder("copies")
	b.Block("start")
	x := b.Param(ir.Kw, "x")
	a := b.Copy(ir.Kw, x)
	c := b.Copy(ir.Kw, a)
	k := b.Copy(ir.Kw, b.Con(7))
	b.Ret(ir.Kw, b.Add(ir.Kw, c, k))

	f := b.Build()
	opt.CopyProp(f)

	copies := 0
	adds := 0
	for _, blk := range f.Blocks {
		for _, ins := range blk.Ins {
			switch ins.Op {
			case ir.Ocopy:
				copies++
			case ir.Oadd:
				adds++
				if ins.Arg[0] != x {
					t.Fatalf("add should read the root value %v, got %v", x, ins.Arg[0])
				}
				if ins.Arg[1].Kind != ir.RCon || f.Constants[ins.Arg[1].Val].Val != 7 {
					t.Fatalf("add should read constant 7, got %v", ins.Arg[1])
				}
			}
		}
	}
	if copies != 0 || adds != 1 {
		t.Fatalf("expected 0 copies and 1 add, got %d copies and %d adds", copies, adds)
	}
}

// TestCopyPropMultipleDefinitions makes sure a value assigned in more than one
// block is not put into the global copy map. PhiElim emits this shape for phi
// destinations; mapping it used to make the map oscillate forever.
func TestCopyPropMultipleDefinitions(t *testing.T) {
	b := builder.NewBuilder("multi_def")
	start := b.Block("start")
	left := b.Block("left")
	right := b.Block("right")
	merge := b.Block("merge")

	b.SetBlock(start)
	p := b.Param(ir.Kw, "p")
	q := b.Param(ir.Kw, "q")
	d := b.Tmp("d", ir.Kw)
	b.Jnz(p, left, right)

	b.SetBlock(left)
	b.Ins(ir.Ocopy, ir.Kw, d, p, ir.Undef, ir.Undef)
	b.Jmp(merge)

	b.SetBlock(right)
	b.Ins(ir.Ocopy, ir.Kw, d, q, ir.Undef, ir.Undef)
	b.Jmp(merge)

	b.SetBlock(merge)
	b.Ret(ir.Kw, d)

	f := b.Build()
	opt.CopyProp(f)

	copies := 0
	for _, blk := range f.Blocks {
		for _, ins := range blk.Ins {
			if ins.Op == ir.Ocopy {
				copies++
			}
		}
	}
	if copies != 2 {
		t.Fatalf("expected both definitions to survive, got %d copies", copies)
	}
}

// TestCopyPropKeepsCopyOfRedefinedSource covers non-SSA input such as
// test/spill1.ssa. A copy of a repeatedly assigned temporary must stay a
// copy; replacing uses with the source would see the later definition.
func TestCopyPropKeepsCopyOfRedefinedSource(t *testing.T) {
	b := builder.NewBuilder("redefined")
	b.Block("start")
	x := b.Param(ir.Kw, "x")
	a := b.Tmp("a", ir.Kw)
	b.Ins(ir.Oadd, ir.Kw, a, x, ir.NewInt(1), ir.Undef)
	c := b.Copy(ir.Kw, a)
	b.Ins(ir.Oadd, ir.Kw, a, a, ir.NewInt(2), ir.Undef)
	b.Ret(ir.Kw, b.Add(ir.Kw, c, a))

	f := b.Build()
	opt.CopyProp(f)

	copies := 0
	for _, blk := range f.Blocks {
		for _, ins := range blk.Ins {
			if ins.Op == ir.Ocopy {
				copies++
			}
		}
	}
	if copies != 1 {
		t.Fatalf("copy of a redefined temporary must survive, got %d copies", copies)
	}
}

func TestPhiElimParallelCopies(t *testing.T) {
	b := builder.NewBuilder("swap")
	start := b.Block("start")
	body := b.Block("body")

	b.SetBlock(start)
	b.Jmp(body)

	b.SetBlock(body)
	lo := b.Tmp("lo", ir.Kw)
	hi := b.Tmp("hi", ir.Kw)
	self := b.Tmp("self", ir.Kw)
	body.Phis = []*ir.Phi{
		{To: lo, Cls: ir.Kw, Args: []ir.Ref{ir.NewInt(0), hi}, Blks: []*ir.Block{start, body}},
		{To: hi, Cls: ir.Kw, Args: []ir.Ref{ir.NewInt(1), lo}, Blks: []*ir.Block{start, body}},
		{To: self, Cls: ir.Kw, Args: []ir.Ref{ir.NewInt(2), self}, Blks: []*ir.Block{start, body}},
	}
	b.Add(ir.Kw, lo, hi)
	b.Jmp(body)

	f := b.Build()
	opt.PhiElim(f)

	// A swap on the @body self-edge needs snapshots before any destination is
	// written. The @start edge has no source/destination overlap, so its two
	// non-self copies can be emitted directly.
	check := func(blk *ir.Block, wantSnaps, wantDests int) {
		t.Helper()
		var snaps, dests []ir.Instruction
		for _, ins := range blk.Ins {
			if ins.Op != ir.Ocopy {
				continue
			}
			switch ins.To {
			case lo, hi, self:
				dests = append(dests, ins)
			default:
				snaps = append(snaps, ins)
			}
		}
		if len(snaps) != wantSnaps || len(dests) != wantDests {
			t.Fatalf("@%s: expected %d snapshots and %d destination copies, got %d/%d",
				blk.Name, wantSnaps, wantDests, len(snaps), len(dests))
		}
		snapTmp := make(map[ir.Ref]bool)
		for _, ins := range snaps {
			snapTmp[ins.To] = true
		}
		for _, ins := range dests {
			if wantSnaps > 0 && !snapTmp[ins.Arg[0]] {
				t.Fatalf("@%s: destination copy does not read a snapshot: %+v", blk.Name, ins)
			}
		}
	}
	// @start defines all three phis with non-overlapping sources. On the
	// @body self-edge `self` is a self-assignment and is dropped, leaving two
	// copies; that edge swaps lo and hi and therefore needs snapshots.
	check(start, 0, 3)
	check(body, 2, 2)
}

// TestSimplifyCFGBypassesEmptyJumpChain checks that retargeting a predecessor
// through one empty block is visible when the next empty block is removed.
func TestSimplifyCFGBypassesEmptyJumpChain(t *testing.T) {
	b := builder.NewBuilder("cfg_simplify_chain")
	start := b.Block("start")
	first := b.Block("first")
	second := b.Block("second")
	done := b.Block("done")
	b.SetBlock(start)
	p := b.Param(ir.Kw, "p")
	b.Jnz(p, first, done)
	b.SetBlock(first)
	b.Jmp(second)
	b.SetBlock(second)
	b.Jmp(done)
	b.SetBlock(done)
	b.Ret(ir.Kw, b.Con(1))

	f := b.Build()
	if !opt.SimplifyCFG(f) {
		t.Fatal("expected empty blocks to be removed")
	}
	if start.S1 != done || start.S2 != done {
		t.Fatalf("predecessors not retargeted: s1=%v s2=%v", start.S1, start.S2)
	}
	for _, blk := range f.Blocks {
		if blk == first || blk == second {
			t.Fatalf("empty jump block @%s survived", blk.Name)
		}
	}
}
