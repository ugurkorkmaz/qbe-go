package analysis

import (
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// FillCost computes a simple spill priority. Use/def counts are accumulated
// with the block's loop weight, so spilling a value in a hot loop is more
// expensive than spilling one in straight-line code.
func FillCost(f *ir.Function) {
	for i := range f.Temps {
		t := &f.Temps[i]
		t.Cost = 0
		t.NDef = 0
		t.NUse = 0
	}

	for _, b := range f.Blocks {
		loop := b.Loop

		// Handle Phis
		for _, p := range b.Phis {
			if p.To.IsTmp() {
				tmpUse(f, p.To, false, 0)
			}
			for i, arg := range p.Args {
				// Phi arguments contribute to cost based on predecessor's loop depth
				argLoop := p.Blks[i].Loop
				tmpUse(f, arg, true, argLoop)
			}
		}

		// Handle Instructions
		for i := range b.Ins {
			ins := &b.Ins[i]
			if ins.To.IsTmp() {
				tmpUse(f, ins.To, false, loop)
			}
			for _, arg := range ins.Arg {
				tmpUse(f, arg, true, loop)
			}
		}

		// Handle Jump
		if b.Jmp.Arg.IsTmp() {
			tmpUse(f, b.Jmp.Arg, true, loop)
		}
	}
}

// tmpUse updates one temporary's use/def count and weighted cost.
// Phi arguments use the predecessor's loop depth because the value is used
// on the incoming edge.
func tmpUse(f *ir.Function, r ir.Ref, isUse bool, loop uint32) {
	if !r.IsTmp() {
		return
	}
	t := &f.Temps[r.Val]
	if isUse {
		t.NUse++
	} else {
		t.NDef++
	}
	t.Cost += loop
}
