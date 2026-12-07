package opt

import (
	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// CopyProp removes copy chains such as:
//
//	%a = copy %b
//	%c = copy %a
//	use %c
//
// by replacing uses with the root value. It also removes a phi when all of
// its arguments resolve to the same value.
//
// CopyProp must run before PhiElim. Phi elimination creates parallel copy
// groups on CFG edges: the same phi destination is assigned in every
// predecessor block. A single global copy-of map cannot represent that
// correctly, and rewriting the source of a destination copy can break swap
// semantics. Restricting propagation to single-definition temporaries keeps
// the map valid for normal SSA copies while leaving phi copies untouched.
func CopyProp(f *ir.Function) {
	// Most functions have neither explicit copies nor a trivially
	// redundant phi. Avoid allocating the maps and recomputing liveness for
	// them.
	needsWork := false
	for _, b := range f.Blocks {
		for i := range b.Ins {
			if b.Ins[i].Op == ir.Ocopy {
				needsWork = true
				break
			}
		}
		for _, p := range b.Phis {
			if len(p.Args) == 0 {
				continue
			}
			same := true
			for _, arg := range p.Args[1:] {
				if arg != p.Args[0] {
					same = false
					break
				}
			}
			if same {
				needsWork = true
			}
		}
		if needsWork {
			break
		}
	}
	if !needsWork {
		return
	}

	// Count definitions. Normal SSA temporaries have exactly one. A phi
	// destination after PhiElim can have one copy per predecessor; those
	// values must not enter the global map.
	// Two definitions are enough to disqualify a temporary; saturating byte
	// counters keep this small.
	defs := make([]uint8, f.NTmp)
	for _, b := range f.Blocks {
		for i := range b.Ins {
			if b.Ins[i].To.IsTmp() && defs[b.Ins[i].To.Val] < 2 {
				defs[b.Ins[i].To.Val]++
			}
		}
		for _, p := range b.Phis {
			if p.To.IsTmp() && defs[p.To.Val] < 2 {
				defs[p.To.Val]++
			}
		}
	}

	cpy := make([]ir.Ref, f.NTmp)
	for i := range cpy {
		cpy[i] = ir.Ref{Kind: ir.RTmp, Val: uint32(i)}
	}
	modified := false

	// Copies. Each destination is visited at most once because only temps
	// with a single definition are candidates. Mapping is therefore
	// monotone and needs no fixed-point iteration over the CFG.
	for _, b := range f.Blocks {
		for i := range b.Ins {
			ins := &b.Ins[i]
			if ins.Op != ir.Ocopy || !ins.To.IsTmp() || defs[ins.To.Val] != 1 {
				continue
			}
			root := findRoot(ins.Arg[0], cpy)
			if root != ins.To && propagatable(root, defs) && !wouldCycle(ins.To, root, cpy) {
				cpy[ins.To.Val] = root
				modified = true
			}
		}
	}

	// Phis whose arguments all resolve to the same root are copies too.
	// Mapping a phi can make another phi redundant, so iterate to a fixed
	// point. Every update assigns a previously unmapped destination, which
	// bounds the loop by the number of phis.
	changed := true
	for changed {
		changed = false
		for _, b := range f.Blocks {
			for _, p := range b.Phis {
				if !p.To.IsTmp() || defs[p.To.Val] != 1 || len(p.Args) == 0 || cpy[p.To.Val] != p.To {
					continue
				}
				root := findRoot(p.Args[0], cpy)
				redundant := true
				for _, arg := range p.Args[1:] {
					if findRoot(arg, cpy) != root {
						redundant = false
						break
					}
				}
				if redundant && root != p.To && propagatable(root, defs) && !wouldCycle(p.To, root, cpy) {
					cpy[p.To.Val] = root
					changed = true
					modified = true
				}
			}
		}
	}

	// Apply replacements.
	for _, b := range f.Blocks {
		newIns := make([]ir.Instruction, 0, len(b.Ins))
		for i := range b.Ins {
			ins := &b.Ins[i]
			for n := 0; n < len(ins.Arg); n++ {
				if ins.Arg[n].IsTmp() {
					ins.Arg[n] = findRoot(ins.Arg[n], cpy)
				}
			}
			// A copy whose destination resolves elsewhere is redundant. A
			// self-assignment is also a no-op.
			if ins.Op == ir.Ocopy && ins.To.IsTmp() {
				if findRoot(ins.To, cpy) != ins.To || ins.Arg[0] == ins.To {
					ins.Op = ir.Onop
					modified = true
					continue
				}
			}
			newIns = append(newIns, *ins)
		}
		b.Ins = newIns

		newPhis := make([]*ir.Phi, 0, len(b.Phis))
		for _, p := range b.Phis {
			if findRoot(p.To, cpy) != p.To {
				continue // redundant phi
			}
			for i := range p.Args {
				if p.Args[i].IsTmp() {
					p.Args[i] = findRoot(p.Args[i], cpy)
				}
			}
			newPhis = append(newPhis, p)
		}
		b.Phis = newPhis

		if b.Jmp.Arg.IsTmp() {
			b.Jmp.Arg = findRoot(b.Jmp.Arg, cpy)
		}
	}

	// Removing copies changes live ranges. Recompute liveness before the
	// spill pass uses b.In/b.Out.
	if modified {
		analysis.Liveness(f)
	}
}

// propagatable reports whether a copy source is safe to substitute. A
// temporary must have a single definition: replacing a use of a copy with a
// repeatedly redefined temporary would observe a newer value. Constants and
// other non-temporary references are always safe.
func propagatable(r ir.Ref, defs []uint8) bool {
	return !r.IsTmp() || defs[r.Val] == 1
}

// findRoot follows the copy map until it reaches a value that maps to
// itself. Non-temporary references are already roots. The iteration cap makes
// a malformed/cyclic map safe: such a copy is left unchanged.
func findRoot(r ir.Ref, cpy []ir.Ref) ir.Ref {
	if !r.IsTmp() {
		return r
	}
	root := r
	for n := 0; n <= len(cpy); n++ {
		next := cpy[root.Val]
		if next == root {
			return root
		}
		if !next.IsTmp() {
			return next
		}
		root = next
	}
	return r
}

// wouldCycle reports whether adding from -> to would create a cycle. For
// example, if to eventually leads back to from, the copy is not propagated.
func wouldCycle(from, to ir.Ref, cpy []ir.Ref) bool {
	if !to.IsTmp() {
		return false
	}
	cur := to
	for n := 0; n <= len(cpy); n++ {
		if cur == from {
			return true
		}
		next := cpy[cur.Val]
		if next == cur {
			return false
		}
		if !next.IsTmp() {
			return false
		}
		cur = next
	}
	return true
}
