package codegen

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/arch"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// RegAllocator maps lowered temporaries to physical registers.
//
// The allocator is global: it builds an interference graph over the whole
// function, coalesces copy-related values whose live ranges do not conflict,
// and colors the resulting groups. Physical ABI registers are modeled as
// precolored live ranges rather than as block-local hints.
type RegAllocator struct {
	F      *ir.Function
	Target arch.Target
}

// NewRegAllocator creates an allocator for one function and target.
func NewRegAllocator(f *ir.Function, t arch.Target) *RegAllocator {
	return &RegAllocator{F: f, Target: t}
}

// Allocate assigns physical registers and rewrites the IR in place.
//
// Spilling runs before this pass and must leave the function colorable with
// the target's register budget. A failure here is a compiler invariant
// violation, so it panics instead of emitting partially allocated code.
func (ra *RegAllocator) Allocate() {
	if !ra.allocateGraph() {
		panic(fmt.Sprintf("codegen: %s: register allocation failed", ra.F.Name))
	}
}
