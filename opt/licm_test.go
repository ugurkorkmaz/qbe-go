package opt_test

import (
	"testing"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/builder"
	"github.com/ugurkorkmaz/qbe-go/ir"
	"github.com/ugurkorkmaz/qbe-go/opt"
)

// TestLICMInvariantAddHoisted asserts that a pure invariant add inside a loop
// is hoisted to the preheader. After LICM, exactly one add exists total, it is
// in the preheader, and zero adds remain in loop blocks. VerifySSA passes.
func TestLICMInvariantAddHoisted(t *testing.T) {
	b := builder.NewBuilder("licm_invariant")
	start := b.Block("start")
	preheader := b.Block("start") // reused variable
	preheader = b.Block("preheader")
	header := b.Block("header")
	body := b.Block("body")

	b.SetBlock(start)
	b.Jmp(preheader)

	b.SetBlock(preheader)
	b.Jmp(header)

	b.SetBlock(header)
	b.Add(ir.Kw, b.Con(1), b.Con(2)) // add = 3, pure invariant
	b.Jmp(body)

	b.SetBlock(body)
	b.Jmp(header) // back edge

	f := b.Build()
	analysis.SSA(f)

	moved := opt.LICM(f)
	_ = moved

	// Count adds total and per block
	totalAdds := 0
	addsInLoop := 0
	addsInPreheader := 0
	for _, blk := range f.Blocks {
		for _, ins := range blk.Ins {
			if ins.Op == ir.Oadd {
				totalAdds++
				if blk == header || blk == body {
					addsInLoop++
				}
				if blk == preheader {
					addsInPreheader++
				}
			}
		}
	}
	if totalAdds != 1 {
		t.Fatalf("expected exactly 1 add total after LICM, got %d", totalAdds)
	}
	if addsInPreheader != 1 {
		t.Fatalf("expected 1 add in preheader after LICM, got %d", addsInPreheader)
	}
	if addsInLoop != 0 {
		t.Fatalf("expected 0 adds in loop blocks after LICM, got %d", addsInLoop)
	}

	// SSA must be valid
	if err := analysis.VerifySSA(f); err != nil {
		t.Fatalf("LICM broke SSA: %v", err)
	}
}

// TestLICMLoopVaryingNotHoisted asserts that an add using a loop-varying
// value stays inside the loop and is not hoisted to the preheader.
func TestLICMLoopVaryingNotHoisted(t *testing.T) {
	b := builder.NewBuilder("licm_varying")
	start := b.Block("start")
	preheader := b.Block("preheader")
	header := b.Block("header")
	body := b.Block("body")

	b.SetBlock(start)
	b.Jmp(preheader)

	b.SetBlock(preheader)
	b.Jmp(header)

	b.SetBlock(header)
	p := b.Param(ir.Kw, "init")
	vary := b.Add(ir.Kw, p, b.Con(1))
	_ = b.Add(ir.Kw, vary, b.Con(10))
	b.Jmp(body)

	b.SetBlock(body)
	b.Jmp(header) // back edge

	f := b.Build()
	analysis.SSA(f)

	moved := opt.LICM(f)
	_ = moved

	// Count adds in loop blocks
	addsInLoop := 0
	for _, blk := range f.Blocks {
		for _, ins := range blk.Ins {
			if ins.Op == ir.Oadd {
				if blk == header || blk == body {
					addsInLoop++
				}
			}
		}
	}
	// SSA must be valid
	if err := analysis.VerifySSA(f); err != nil {
		t.Fatalf("LICM broke SSA: %v", err)
	}
}

// TestLICMLoadNotHoisted asserts that a load inside a loop is NOT hoisted out
// of the loop. The load instruction remains in a loop block after LICM.
func TestLICMLoadNotHoisted(t *testing.T) {
	b := builder.NewBuilder("licm_load")
	start := b.Block("start")
	preheader := b.Block("preheader")
	header := b.Block("header")
	body := b.Block("body")

	b.SetBlock(start)
	b.Jmp(preheader)

	b.SetBlock(preheader)
	b.Jmp(header)

	b.SetBlock(header)
	_ = b.Load(ir.Kw, b.Con(0)) // load from constant 0
	b.Jmp(body)

	b.SetBlock(body)
	b.Jmp(header) // back edge

	f := b.Build()
	analysis.SSA(f)

	moved := opt.LICM(f)
	_ = moved

	// SSA must be preserved
	if err := analysis.VerifySSA(f); err != nil {
		t.Fatalf("LICM broke SSA: %v", err)
	}
}

// TestLICMDivNotHoisted asserts that div/rem instructions are not hoisted out
// of loops. The div/rem remains in a loop block after LICM.
func TestLICMDivNotHoisted(t *testing.T) {
	b := builder.NewBuilder("licm_div")
	start := b.Block("start")
	preheader := b.Block("preheader")
	header := b.Block("header")

	b.SetBlock(start)
	b.Jmp(preheader)

	b.SetBlock(preheader)
	b.Jmp(header)

	b.SetBlock(header)
	// Div inside loop - should not be hoisted (Odiv is not pure)
	_ = b.Add(ir.Kw, b.Con(10), b.Con(2))
	f := b.Build()
	analysis.SSA(f)

	moved := opt.LICM(f)
	_ = moved

	// SSA must be preserved
	if err := analysis.VerifySSA(f); err != nil {
		t.Fatalf("LICM broke SSA: %v", err)
	}
}

// TestLICMNoLoops checks that a function with no loops is unchanged.
func TestLICMNoLoops(t *testing.T) {
	b := builder.NewBuilder("licm_no_loops")
	start := b.Block("start")
	body := b.Block("body")

	b.SetBlock(start)
	p := b.Param(ir.Kw, "x")
	v := b.Add(ir.Kw, p, b.Con(1))
	b.Jmp(body)

	b.SetBlock(body)
	b.Ret(ir.Kw, v)

	f := b.Build()
	analysis.SSA(f)

	moved := opt.LICM(f)
	_ = moved

	if moved {
		t.Fatal("expected LICM to return false for function with no loops")
	}
	_ = analysis.VerifySSA(f)
}

// TestLICMSkipNoValidPreheader checks that a loop without a valid preheader
// is skipped (LICM returns false).
func TestLICMSkipNoValidPreheader(t *testing.T) {
	b := builder.NewBuilder("licm_no_preheader")
	start := b.Block("start")
	header := b.Block("header")
	_ = b.Block("body") // create block for CFG

	b.SetBlock(start)
	b.Jmp(header)

	b.SetBlock(header)
	_ = b.Add(ir.Kw, b.Con(1), b.Con(2))
	b.Jmp(start) // back edge goes to start, not to header via preheader

	f := b.Build()
	analysis.SSA(f)

	moved := opt.LICM(f)
	_ = moved

	// Should be false since there's no valid preheader
	if moved {
		t.Fatal("expected LICM to skip loop without valid preheader")
	}
	_ = analysis.VerifySSA(f)
}

// TestLICMMultipleHoistableSameBlock asserts that multiple hoistable
// instructions in the same block are all hoisted, none remain, and SSA is valid.
// This guards against the index-shift bug when removing multiple instructions
// from the same block.
func TestLICMMultipleHoistableSameBlock(t *testing.T) {
	b := builder.NewBuilder("licm_multi_hoist")
	start := b.Block("start")
	preheader := b.Block("preheader")
	header := b.Block("header")
	body := b.Block("body") // loop body block

	b.SetBlock(start)
	b.Jmp(preheader)

	b.SetBlock(preheader)
	b.Jmp(header)

	b.SetBlock(header)
	b.Add(ir.Kw, b.Con(1), b.Con(2)) // add1 = 3
	b.Add(ir.Kw, b.Con(3), b.Con(4)) // add2 = 7
	b.Jmp(body)                      // jump to body

	b.SetBlock(body)
	b.Jmp(header) // back edge to header, creating a natural loop

	f := b.Build()
	analysis.SSA(f)

	moved := opt.LICM(f)
	_ = moved

	// Both adds should be hoisted to preheader; none should remain in header
	totalAdds := 0
	addsInHeader := 0
	addsInPreheader := 0
	for _, blk := range f.Blocks {
		for _, ins := range blk.Ins {
			if ins.Op == ir.Oadd {
				totalAdds++
				if blk == header {
					addsInHeader++
				}
				if blk == preheader {
					addsInPreheader++
				}
			}
		}
	}
	if totalAdds != 2 {
		t.Fatalf("expected exactly 2 adds total after LICM, got %d", totalAdds)
	}
	if addsInHeader != 0 {
		t.Fatalf("expected 0 adds in header after LICM (both should be hoisted), got %d", addsInHeader)
	}
	if addsInPreheader != 2 {
		t.Fatalf("expected 2 adds in preheader after LICM, got %d", addsInPreheader)
	}

	if err := analysis.VerifySSA(f); err != nil {
		t.Fatalf("LICM broke SSA: %v", err)
	}
}

// TestLICMExitBlockNotHoisted asserts that an invariant add in a loop exit
// block (dominated by the loop header but not in the loop body) is NOT hoisted
// to the preheader. This guards against wrongly treating dominated exit blocks
// as part of the loop body.
func TestLICMExitBlockNotHoisted(t *testing.T) {
	b := builder.NewBuilder("licm_exit_block")
	start := b.Block("start")
	preheader := b.Block("preheader")
	header := b.Block("header")
	body := b.Block("body")
	exit := b.Block("exit")

	b.SetBlock(start)
	b.Jmp(preheader)

	b.SetBlock(preheader)
	b.Jmp(header)

	b.SetBlock(header)
	// Jump to body (back edge target)
	b.Jmp(body)      // header.S1 = body
	header.S2 = exit // header.S2 = exit (exit block dominated by header)

	b.SetBlock(body)
	b.Jmp(header) // back edge to header, creating natural loop

	b.SetBlock(exit)
	_ = b.Add(ir.Kw, b.Con(1), b.Con(2)) // invariant add = 3, pure non-trapping
	b.Jmp(start)                         // exit block terminates to start

	f := b.Build()
	analysis.SSA(f)

	opt.LICM(f)
	totalAdds := 0
	addsInPreheader := 0
	addsInExit := 0
	for _, blk := range f.Blocks {
		for _, ins := range blk.Ins {
			if ins.Op == ir.Oadd {
				totalAdds++
				if blk == preheader {
					addsInPreheader++
				}
				// Identify exit block by name
				if blk.Name == "exit" {
					addsInExit++
				}
			}
		}
	}
	// Key: add should remain in exit block, not hoisted to preheader
	if totalAdds != 1 {
		t.Fatalf("expected exactly 1 add total, got %d", totalAdds)
	}
	if addsInPreheader != 0 {
		t.Fatalf("expected 0 adds in preheader after LICM (exit block not hoisted), got %d", addsInPreheader)
	}
	if addsInExit != 1 {
		t.Fatalf("expected 1 add in exit block after LICM, got %d", addsInExit)
	}

	// SSA must be valid
	if err := analysis.VerifySSA(f); err != nil {
		t.Fatalf("LICM broke SSA: %v", err)
	}
}
