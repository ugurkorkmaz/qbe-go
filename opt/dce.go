package opt

import (
	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/ir"
	"github.com/ugurkorkmaz/qbe-go/util"
)

// DCE removes instructions whose results are unused and that have no side
// effects. It scans each block backwards and starts from b.Out liveness.
//
// Important: b.Out must describe the current temporaries. Call Liveness (or
// analysis.SSA/Prepare) after renaming or rewriting the function, otherwise
// a live definition can look dead.
//
// Example: "%x =w add 1, 2" is removable when %x has no uses. A store or a
// call is kept even when it has no result.
func DCE(f *ir.Function) {
	changed := true
	for changed {
		// Earlier passes can add or remove definitions, so refresh block
		// live-out sets before deciding whether a definition is dead.
		analysis.Liveness(f)
		changed = false
		live := util.NewBitSet(f.NTmp)
		for _, b := range f.Blocks {
			// Start with LiveOut set (from Liveness analysis)
			// Note: Ideally, we should re-run Liveness analysis if global liveness changed.
			// However, simple local checking with convergence is often sufficient for local DCE.
			live.Reset()
			live.Copy(b.Out)

			// Jumps use value
			if b.Jmp.Arg.Kind == ir.RTmp {
				live.Set(b.Jmp.Arg.Val)
			}

			// Scan Instructions Backwards
			isDead := make([]bool, len(b.Ins))

			for i := len(b.Ins) - 1; i >= 0; i-- {
				ins := &b.Ins[i]
				dead := false

				// Check if instruction defines a Temp that is NOT live
				// And has no side effects (like Store, Call)
				if ins.To.Kind == ir.RTmp {
					if !live.Has(ins.To.Val) && !ins.HasSideEffects() {
						dead = true
						changed = true
					}
				} else if ins.To.IsUndef() && !ins.HasSideEffects() {
					// Instruction produces nothing and has no side effects? Dead.
					dead = true
					changed = true
				}

				if !dead {
					// Instruction is live.
					// It kills liveness of its Output (Def)
					if ins.To.Kind == ir.RTmp {
						live.Clear(ins.To.Val)
					}
					// It generates liveness for its Inputs (Uses)
					for _, arg := range ins.Arg {
						if arg.Kind == ir.RTmp {
							live.Set(arg.Val)
						}
					}
				}
				isDead[i] = dead
			}

			// Rebuild instructions if changed
			if changed {
				newIns := make([]ir.Instruction, 0, len(b.Ins))
				for i, ins := range b.Ins {
					if !isDead[i] {
						newIns = append(newIns, ins)
					}
				}
				b.Ins = newIns
			}

			// Handle Phis
			// Phis define variables used inside the block.
			// But Phis depend on b.In liveness.
			// Iterative backward pass updates 'live' set up to the top of the block.
			// 'live' now represents the LiveIn set effectively.

			newPhis := make([]*ir.Phi, 0, len(b.Phis))
			for _, p := range b.Phis {
				if p.To.Kind == ir.RTmp && live.Has(p.To.Val) {
					newPhis = append(newPhis, p)
					// Phi inputs are uses in Predecessor blocks.
					// We don't update pred blocks in this pass, but next iteration (or previous) handles it.
				} else if p.To.Kind != ir.RTmp {
					newPhis = append(newPhis, p)
				} else {
					// Phi is dead
					changed = true
				}
			}
			b.Phis = newPhis
		}
	}
}
