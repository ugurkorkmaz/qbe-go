package opt

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// phiCopy is one assignment in a parallel copy group emitted by PhiElim.
type phiCopy struct {
	to  ir.Ref
	arg ir.Ref
	cls ir.Class
}

// buildParallelCopies lowers a group of assignments that must happen in
// parallel into sequential copies.
//
// Copies that do not read another destination are emitted directly. Only
// swap- or cycle-style groups need a snapshot of every source, which is taken
// before any destination is written. This keeps the common loop-carried case
// at one copy per phi instead of two.
//
// Self-assignments are dropped: they have no effect and would only add
// pressure.
func buildParallelCopies(f *ir.Function, copies []phiCopy) []ir.Instruction {
	live := make([]phiCopy, 0, len(copies))
	for _, cp := range copies {
		if cp.arg != cp.to {
			live = append(live, cp)
		}
	}
	if len(live) == 0 {
		return nil
	}

	dest := make(map[uint32]bool, len(live))
	for _, cp := range live {
		if cp.to.IsTmp() {
			dest[cp.to.Val] = true
		}
	}

	// Copies whose source is not another destination can run directly: no
	// later assignment in the group can overwrite the source. Copies that
	// read a destination need a snapshot taken before any destination is
	// written so swaps and cycles preserve parallel semantics.
	var out []ir.Instruction
	tmps := make([]ir.Ref, len(live))
	unsafe := make([]bool, len(live))
	for i, cp := range live {
		if cp.arg.IsTmp() && dest[cp.arg.Val] {
			unsafe[i] = true
			tmps[i] = f.NewTmp("phi", cp.cls)
			out = append(out, ir.Instruction{
				Op:  ir.Ocopy,
				Cls: cp.cls,
				To:  tmps[i],
				Arg: [3]ir.Ref{cp.arg, ir.Undef, ir.Undef},
			})
		}
	}
	for i, cp := range live {
		if unsafe[i] {
			continue
		}
		out = append(out, ir.Instruction{
			Op:  ir.Ocopy,
			Cls: cp.cls,
			To:  cp.to,
			Arg: [3]ir.Ref{cp.arg, ir.Undef, ir.Undef},
		})
	}
	for i, cp := range live {
		if unsafe[i] {
			out = append(out, ir.Instruction{
				Op:  ir.Ocopy,
				Cls: cp.cls,
				To:  cp.to,
				Arg: [3]ir.Ref{tmps[i], ir.Undef, ir.Undef},
			})
		}
	}
	return out
}

// PhiElim lowers phi nodes to ordinary copies on control-flow edges.
//
// Example:
//
//	@merge
//	  %x =w phi @then %a, @else %b
//
// becomes, conceptually:
//
//	@then: copy %x, %a
//	@else: copy %x, %b
//
// If a predecessor has multiple successors, a critical-edge block is
// created so the copies run only on the intended edge.
//
// All phi copies on one edge are parallel. Copies with independent sources are
// emitted directly; copies whose source is also a destination use temporary
// snapshots so swaps stay correct:
//
//	(a,b) = (b,a)
//
// CopyProp runs before this pass. It must not rewrite these parallel copy
// groups, because the same destination is defined on several edges.
func PhiElim(f *ir.Function) {
	// Map: (Predecessor Block) -> (Successor Block) -> []phiCopy
	edgeCopies := make(map[*ir.Block]map[*ir.Block][]phiCopy)

	for _, b := range f.Blocks {
		if len(b.Phis) == 0 {
			continue
		}

		for _, p := range b.Phis {
			for i, arg := range p.Args {
				pred := p.Blks[i]
				if edgeCopies[pred] == nil {
					edgeCopies[pred] = make(map[*ir.Block][]phiCopy)
				}
				edgeCopies[pred][b] = append(edgeCopies[pred][b], phiCopy{p.To, arg, p.Cls})
			}
		}
		b.Phis = nil // Remove Phi nodes from block
	}

	splitCache := make(map[[2]uint32]*ir.Block)

	for pred, succs := range edgeCopies {
		for succ, copies := range succs {
			copyIns := buildParallelCopies(f, copies)
			if len(copyIns) == 0 {
				continue
			}

			// Decide where to insert these copy instructions.
			if pred.S2 == nil {
				// Single successor: insert before the jump.
				pred.Ins = append(pred.Ins, copyIns...)
			} else {
				// Multiple successors: edge splitting creates a block with its
				// own jump, so copies run only on this edge.
				key := [2]uint32{pred.Id, succ.Id}
				split, exists := splitCache[key]
				if !exists {
					split = &ir.Block{
						Name: fmt.Sprintf("crit_%d_%d", pred.Id, succ.Id),
						Id:   f.NBlk,
					}
					f.NBlk++
					split.Jmp = ir.Jump{Type: ir.Jjmp, Arg: ir.Undef}
					split.S1 = succ

					if pred.S1 == succ {
						pred.S1 = split
					} else if pred.S2 == succ {
						pred.S2 = split
					}

					f.Blocks = append(f.Blocks, split)
					splitCache[key] = split
				}
				split.Ins = append(split.Ins, copyIns...)
			}
		}
	}

	// Re-run analyses since CFG and instructions have changed.
	analysis.FillPreds(f)
	analysis.FillRPO(f)
	analysis.Liveness(f)
}
