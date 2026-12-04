package opt

import (
	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// CopyProp removes chains such as:
//
//	%a = copy %b
//	%c = copy %a
//	use %c
//
// by replacing uses with the root value. It also removes a phi when all of
// its arguments resolve to the same value.
//
// CopyProp is not currently part of the default pipeline. It assumes acyclic
// copy chains; malformed cyclic aliases would keep findRoot walking forever.
func CopyProp(f *ir.Function) {
	// 1. Build a 'copy-of' map
	cpy := make([]ir.Ref, f.NTmp)
	for i := range cpy {
		cpy[i] = ir.Ref{Kind: ir.RTmp, Val: uint32(i)}
	}

	changed := true
	for changed {
		changed = false
		for _, b := range f.Blocks {
			// Handle instructions
			for i := range b.Ins {
				ins := &b.Ins[i]
				if ins.Op == ir.Ocopy && ins.To.IsTmp() && ins.Arg[0].IsTmp() {
					oldRef := ins.To.Val
					newRef := findRoot(ins.Arg[0], cpy)
					// Do not create a cycle such as a -> b -> a.
					if cpy[oldRef] != newRef && !wouldCycle(ins.To, newRef, cpy) {
						cpy[oldRef] = newRef
						changed = true
					}
				}
			}
			// Handle Phis: if all args of a Phi are the same, it's a copy
			for _, p := range b.Phis {
				if len(p.Args) == 0 {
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
				if redundant {
					oldRef := p.To.Val
					if cpy[oldRef] != root && !wouldCycle(p.To, root, cpy) {
						cpy[oldRef] = root
						changed = true
					}
				}
			}
		}
	}

	// 2. Apply replacements
	for _, b := range f.Blocks {
		// Instructions
		var newIns []ir.Instruction
		for i := range b.Ins {
			ins := &b.Ins[i]
			// Replace uses in any instruction
			for n := 0; n < 3; n++ {
				if ins.Arg[n].IsTmp() {
					ins.Arg[n] = findRoot(ins.Arg[n], cpy)
				}
			}
			// If this was a redundant copy, turn it into NOP
			if ins.Op == ir.Ocopy && ins.To.IsTmp() {
				if findRoot(ins.To, cpy) != ins.To {
					ins.Op = ir.Onop
					continue
				}
			}
			newIns = append(newIns, *ins)
		}
		b.Ins = newIns

		// Phis
		var newPhis []*ir.Phi
		for _, p := range b.Phis {
			if findRoot(p.To, cpy) != p.To {
				continue // redundant Phi
			}
			for i := range p.Args {
				if p.Args[i].IsTmp() {
					p.Args[i] = findRoot(p.Args[i], cpy)
				}
			}
			newPhis = append(newPhis, p)
		}
		b.Phis = newPhis

		// Jump
		if b.Jmp.Arg.IsTmp() {
			b.Jmp.Arg = findRoot(b.Jmp.Arg, cpy)
		}
	}

	// Removing copies changes live ranges. Recompute liveness before the
	// spill pass uses b.In/b.Out.
	analysis.Liveness(f)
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
