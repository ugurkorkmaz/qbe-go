package analysis

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/ir"
)

// IsSSA reports whether the function's temporaries have at most one
// definition. The backend accepts some non-SSA input (for example spill1.ssa),
// so callers can use this to decide whether strict SSA verification applies.
func IsSSA(f *ir.Function) bool {
	// Only "zero, one, or more than one" matters, so byte counters with
	// saturation are enough and halve the allocation size.
	defs := make([]uint8, f.NTmp)
	for _, b := range f.Blocks {
		for _, p := range b.Phis {
			if p.To.IsTmp() && p.To.Val >= 64 {
				if defs[p.To.Val] < 2 {
					defs[p.To.Val]++
				}
			}
		}
		for i := range b.Ins {
			ins := &b.Ins[i]
			if ins.To.IsTmp() && ins.To.Val >= 64 {
				if defs[ins.To.Val] < 2 {
					defs[ins.To.Val]++
				}
			}
		}
	}
	for _, count := range defs {
		if count > 1 {
			return false
		}
	}
	return true
}

// VerifyFunction checks structural IR invariants that must hold throughout
// the pipeline, including after phi elimination when the function is no
// longer in SSA form.
func VerifyFunction(f *ir.Function) error {
	return verify(f, false, true)
}

// VerifySSA checks both structural invariants and the SSA rules: no repeated
// definitions and every use dominated by its definition.
func VerifySSA(f *ir.Function) error {
	return verify(f, true, false)
}

// Verify runs the structural and optional SSA checks in one pass. The pipeline
// uses this to avoid scanning the whole function twice after every stage.
func Verify(f *ir.Function, ssa bool) error {
	return verify(f, ssa, true)
}

func verify(f *ir.Function, ssa, structural bool) error {
	if f == nil {
		return fmt.Errorf("nil function")
	}
	if f.Start == nil {
		return fmt.Errorf("function %s has no entry block", f.Name)
	}

	// RPO assigns contiguous IDs to every reachable block. Use that dense
	// representation for the common case and fall back to a map only for
	// hand-built or malformed IR.
	var byID []bool
	var byPtr map[*ir.Block]bool
	validIDs := f.NBlk == uint32(len(f.Blocks))
	if validIDs {
		for _, b := range f.Blocks {
			if b == nil || b.Id >= f.NBlk {
				validIDs = false
				break
			}
		}
	}
	if validIDs {
		byID = make([]bool, f.NBlk)
	} else {
		byPtr = make(map[*ir.Block]bool, len(f.Blocks))
	}
	hasBlock := func(b *ir.Block) bool {
		if b == nil {
			return false
		}
		if byID != nil {
			return b.Id < f.NBlk && byID[b.Id]
		}
		return byPtr[b]
	}

	var defs []int
	var defBlock []*ir.Block
	if ssa {
		defs = make([]int, f.NTmp)
		defBlock = make([]*ir.Block, f.NTmp)
	}

	for _, b := range f.Blocks {
		if b == nil {
			return fmt.Errorf("function %s contains a nil block", f.Name)
		}
		if byID != nil {
			if byID[b.Id] {
				return fmt.Errorf("function %s contains duplicate block @%s", f.Name, b.Name)
			}
			byID[b.Id] = true
		} else {
			if byPtr[b] {
				return fmt.Errorf("function %s contains duplicate block @%s", f.Name, b.Name)
			}
			byPtr[b] = true
		}
		if ssa {
			for _, p := range b.Phis {
				if p != nil && p.To.IsTmp() && p.To.Val >= 64 && p.To.Val < f.NTmp {
					defs[p.To.Val]++
					if defBlock[p.To.Val] == nil {
						defBlock[p.To.Val] = b
					}
				}
			}
			for i := range b.Ins {
				ins := &b.Ins[i]
				if ins.To.IsTmp() && ins.To.Val >= 64 && ins.To.Val < f.NTmp {
					defs[ins.To.Val]++
					if defBlock[ins.To.Val] == nil {
						defBlock[ins.To.Val] = b
					}
				}
			}
		}
	}
	if !hasBlock(f.Start) {
		return fmt.Errorf("entry block @%s is not present in function %s", f.Start.Name, f.Name)
	}

	if ssa {
		for t, count := range defs {
			if t >= 64 && count > 1 {
				return fmt.Errorf("temporary %%%d defined %d times (SSA requires exactly one definition)", t, count)
			}
		}
	}
	dom := dominanceRanges{}
	if ssa {
		dom = newDominanceRanges(f)
	}

	for _, b := range f.Blocks {
		for _, p := range b.Phis {
			if structural {
				if p == nil {
					return fmt.Errorf("@%s contains a nil phi", b.Name)
				}
				if p.To.IsTmp() && p.To.Val >= f.NTmp {
					return fmt.Errorf("@%s phi defines out-of-range temporary %%%d", b.Name, p.To.Val)
				}
				if len(p.Args) != len(p.Blks) {
					return fmt.Errorf("@%s phi %%%d has %d arguments for %d predecessors",
						b.Name, p.To.Val, len(p.Args), len(p.Blks))
				}
				if b.Pred != nil && len(p.Blks) != len(b.Pred) {
					return fmt.Errorf("@%s phi %%%d has %d predecessor entries for %d predecessors",
						b.Name, p.To.Val, len(p.Blks), len(b.Pred))
				}
			}
			if p == nil {
				continue
			}
			seen := make(map[*ir.Block]bool, len(p.Blks))
			for i, pred := range p.Blks {
				if structural {
					if pred == nil || !hasBlock(pred) {
						return fmt.Errorf("@%s phi %%%d has invalid predecessor %d", b.Name, p.To.Val, i)
					}
					if pred.S1 != b && pred.S2 != b {
						return fmt.Errorf("@%s phi %%%d predecessor @%s does not branch to @%s",
							b.Name, p.To.Val, pred.Name, b.Name)
					}
					if seen[pred] {
						return fmt.Errorf("@%s phi %%%d lists predecessor @%s more than once",
							b.Name, p.To.Val, pred.Name)
					}
					seen[pred] = true
					if err := verifyRef(f, p.Args[i], b, "phi argument"); err != nil {
						return err
					}
				}
				if ssa && i < len(p.Args) {
					if err := checkEdgeUse(p.Args[i], pred, defBlock, dom); err != nil {
						return fmt.Errorf("phi in @%s: %w", b.Name, err)
					}
				}
			}
		}

		for i := range b.Ins {
			ins := &b.Ins[i]
			if structural {
				if ins.To.IsTmp() && ins.To.Val >= f.NTmp {
					return fmt.Errorf("@%s %s defines out-of-range temporary %%%d", b.Name, ins.Op, ins.To.Val)
				}
			}
			for _, arg := range ins.Arg {
				if structural {
					if err := verifyRef(f, arg, b, "operand"); err != nil {
						return err
					}
				}
				if ssa {
					if err := checkUse(f, arg, b, defBlock, dom); err != nil {
						return fmt.Errorf("instruction %s in @%s: %w", ins.Op, b.Name, err)
					}
				}
			}
		}
		if structural {
			if b.Jmp.Arg.IsTmp() && b.Jmp.Arg.Val >= f.NTmp {
				return fmt.Errorf("@%s jump uses out-of-range temporary %%%d", b.Name, b.Jmp.Arg.Val)
			}
			if err := verifyRef(f, b.Jmp.Arg, b, "jump operand"); err != nil {
				return err
			}
		}
		if ssa {
			if err := checkUse(f, b.Jmp.Arg, b, defBlock, dom); err != nil {
				return fmt.Errorf("jump in @%s: %w", b.Name, err)
			}
		}

		if structural {
			switch b.Jmp.Type {
			case ir.Jjmp:
				// A nil successor is the internal epilogue marker produced by
				// return lowering. A non-nil successor must be a real block.
				if b.S1 != nil && !hasBlock(b.S1) {
					return fmt.Errorf("@%s has an invalid unconditional successor", b.Name)
				}
			case ir.Jjnz:
				if b.S1 == nil || b.S2 == nil || !hasBlock(b.S1) || !hasBlock(b.S2) {
					return fmt.Errorf("@%s has invalid conditional successors", b.Name)
				}
			case ir.Jret, ir.Jretw, ir.Jretl, ir.Jrets, ir.Jretd, ir.Jretc, ir.Jhlt:
				// Return and halt terminators have no successors. A stale
				// S1/S2 from an earlier fallthrough would confuse CFG analyses.
				if b.S1 != nil || b.S2 != nil {
					return fmt.Errorf("@%s return has successors", b.Name)
				}
			case ir.Jxxx:
				return fmt.Errorf("@%s has no terminator", b.Name)
			}
		}
	}
	return nil
}

func verifyRef(f *ir.Function, r ir.Ref, b *ir.Block, what string) error {
	switch r.Kind {
	case ir.RTmp:
		if r.Val >= f.NTmp {
			return fmt.Errorf("@%s %s uses out-of-range temporary %%%d", b.Name, what, r.Val)
		}
	case ir.RCon:
		if int(r.Val) >= len(f.Constants) {
			return fmt.Errorf("@%s %s uses out-of-range constant c%d", b.Name, what, r.Val)
		}
	}
	return nil
}

// dominanceRanges stores DFS entry/exit numbers for the dominator tree, giving
// O(1) dominance checks instead of walking Idom for every operand.
type dominanceRanges struct {
	in, out []uint32
	ok      bool
}

func newDominanceRanges(f *ir.Function) dominanceRanges {
	if f.Start == nil || f.NBlk == 0 || uint32(len(f.Blocks)) > f.NBlk {
		return dominanceRanges{}
	}
	in := make([]uint32, f.NBlk)
	out := make([]uint32, f.NBlk)
	seen := make([]bool, f.NBlk)
	var clock, visited uint32
	var walk func(*ir.Block) bool
	walk = func(b *ir.Block) bool {
		if b == nil || b.Id >= f.NBlk || seen[b.Id] {
			return false
		}
		seen[b.Id] = true
		visited++
		clock++
		in[b.Id] = clock
		for child := b.Dom; child != nil; child = child.DLink {
			if !walk(child) {
				return false
			}
		}
		clock++
		out[b.Id] = clock
		return true
	}
	if !walk(f.Start) || int(visited) != len(f.Blocks) {
		return dominanceRanges{}
	}
	return dominanceRanges{in: in, out: out, ok: true}
}

func (d dominanceRanges) dominates(def, use *ir.Block) bool {
	if def == nil || use == nil {
		return false
	}
	if !d.ok || def.Id >= uint32(len(d.in)) || use.Id >= uint32(len(d.in)) {
		return IsDom(def, use)
	}
	return d.in[def.Id] <= d.in[use.Id] && d.out[use.Id] <= d.out[def.Id]
}

func checkUse(f *ir.Function, r ir.Ref, useBlock *ir.Block, defBlock []*ir.Block, dom dominanceRanges) error {
	if !r.IsTmp() || r.Val < 64 {
		return nil
	}
	def := defBlock[r.Val]
	if def == nil {
		return fmt.Errorf("temporary %%%d is used but never defined", r.Val)
	}
	if !dom.dominates(def, useBlock) {
		return fmt.Errorf("use of %%%d in @%s is not dominated by its definition in @%s",
			r.Val, useBlock.Name, def.Name)
	}
	return nil
}

// checkEdgeUse verifies a phi argument on a specific predecessor edge. The
// defining block must dominate the predecessor block, not the phi block.
func checkEdgeUse(r ir.Ref, pred *ir.Block, defBlock []*ir.Block, dom dominanceRanges) error {
	if !r.IsTmp() || r.Val < 64 {
		return nil
	}
	def := defBlock[r.Val]
	if def == nil {
		return fmt.Errorf("temporary %%%d is used but never defined", r.Val)
	}
	if def != pred && !dom.dominates(def, pred) {
		return fmt.Errorf("phi argument %%%d from @%s is not dominated by its definition in @%s",
			r.Val, pred.Name, def.Name)
	}
	return nil
}
