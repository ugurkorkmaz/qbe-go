package opt

import (
	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// SimplifyCFG removes empty jump-only blocks and merges single-predecessor
// fallthrough blocks. It runs after register allocation, when copy removal has
// exposed the final empty scaffolding and the CFG no longer contains phis.
func SimplifyCFG(f *ir.Function) bool {
	if f.Start == nil {
		return false
	}
	hasEmpty := false
	for _, b := range f.Blocks {
		if emptyJumpBlock(b) {
			hasEmpty = true
			break
		}
	}
	if !hasEmpty {
		return false
	}

	changedAny := false
	for {
		analysis.FillPreds(f)
		changed := false

		// Bypass empty blocks that only jump to another block.
		for i := 0; i < len(f.Blocks); i++ {
			b := f.Blocks[i]
			if b == nil || len(b.Phis) > 0 || !emptyJumpBlock(b) {
				continue
			}
			target := b.S1
			if target == nil || target == b || len(target.Phis) > 0 {
				continue
			}
			if b == f.Start {
				f.Start = target
			} else {
				for _, pred := range b.Pred {
					if pred == b {
						continue
					}
					if pred.S1 == b {
						pred.S1 = target
					}
					if pred.S2 == b {
						pred.S2 = target
					}
				}
			}
			removeBlock(f, b)
			changed = true
			changedAny = true
			// Recompute predecessor lists before bypassing another block:
			// the previous removal can make a predecessor reachable through
			// a block that was not in its old Pred slice.
			break
		}
		if changed {
			continue
		}

		// Merge a block into its sole unconditional predecessor. Empty-block
		// bypass above handles most scaffolding; this also folds real code
		// into the predecessor and removes its branch.
		for i := 0; i < len(f.Blocks); i++ {
			b := f.Blocks[i]
			if b == nil || b == f.Start || len(b.Phis) > 0 || len(b.Pred) != 1 {
				continue
			}
			pred := b.Pred[0]
			if pred == b || pred.Jmp.Type != ir.Jjmp || pred.S1 != b || pred.S2 != nil {
				continue
			}
			if (b.S1 != nil && len(b.S1.Phis) > 0) ||
				(b.S2 != nil && len(b.S2.Phis) > 0) {
				continue
			}
			pred.Ins = append(pred.Ins, b.Ins...)
			pred.Jmp = b.Jmp
			pred.S1 = b.S1
			pred.S2 = b.S2
			removeBlock(f, b)
			changed = true
			changedAny = true
			break
		}
		if !changed {
			break
		}
	}

	if changedAny {
		analysis.FillRPO(f)
		analysis.FillPreds(f)
	}
	return changedAny
}

func emptyJumpBlock(b *ir.Block) bool {
	if b.Jmp.Type != ir.Jjmp || b.S1 == nil {
		return false
	}
	for i := range b.Ins {
		if b.Ins[i].Op != ir.Onop {
			return false
		}
	}
	return true
}

func removeBlock(f *ir.Function, b *ir.Block) {
	for i, other := range f.Blocks {
		if other == b {
			f.Blocks = append(f.Blocks[:i], f.Blocks[i+1:]...)
			return
		}
	}
}
