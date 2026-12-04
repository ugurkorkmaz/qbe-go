package codegen_test

import (
	"testing"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/builder"
	"github.com/ugurkorkmaz/qbe-go/codegen"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// TestRegAlloc verifies that allocation leaves no temporary references in a
// small function.
func TestRegAlloc(t *testing.T) {
	b := builder.NewBuilder("ra")
	b.Block("start")

	p1 := b.Param(ir.Kw, "a")
	v1 := b.Add(ir.Kw, p1, b.Con(10))
	v2 := b.Add(ir.Kw, v1, b.Con(20))
	b.Ret(ir.Kw, v2)

	f := b.Build()
	target := &arm64.ARM64Target{Apple: false}

	analysis.SSA(f)
	codegen.Spill(f, target)
	target.ABI0(f)

	ra := codegen.NewRegAllocator(f, target)
	ra.Allocate()

	// Check if all used temporaries are now physical registers
	for _, blk := range f.Blocks {
		for _, ins := range blk.Ins {
			if ins.To.IsTmp() {
				t.Errorf("Instruction result is still a temporary: %v", ins.To)
			}
			for _, arg := range ins.Arg {
				if arg.IsTmp() {
					t.Errorf("Instruction argument is still a temporary: %v", arg)
				}
			}
		}
		if blk.Jmp.Arg.IsTmp() {
			t.Errorf("Jump argument is still a temporary: %v", blk.Jmp.Arg)
		}
	}
}

// TestRegAllocCoalescesCopyChain verifies that global coalescing removes an
// ABI parameter copy, a chain of source copies, and the return copy.
func TestRegAllocCoalescesCopyChain(t *testing.T) {
	b := builder.NewBuilder("ra_copies")
	b.Block("start")

	p := b.Param(ir.Kw, "a")
	a := b.Copy(ir.Kw, p)
	c := b.Copy(ir.Kw, a)
	b.Ret(ir.Kw, c)

	f := b.Build()
	target := &arm64.ARM64Target{Apple: false}

	analysis.SSA(f)
	codegen.Spill(f, target)
	target.ABI0(f)
	codegen.NewRegAllocator(f, target).Allocate()

	copies := 0
	for _, blk := range f.Blocks {
		for _, ins := range blk.Ins {
			if ins.Op == ir.Ocopy {
				copies++
			}
		}
	}
	if copies != 0 {
		t.Fatalf("expected the copy chain to coalesce, %d copies remain", copies)
	}
	if len(f.CalleeSaved) != 0 {
		t.Fatalf("expected caller-saved allocation, got callee-saved %v", f.CalleeSaved)
	}
}
