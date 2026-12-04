package opt

import (
	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// SplitBlockLocalDefs gives fresh names to repeated definitions when every
// definition and use of that temporary is confined to one block. QBE permits
// non-SSA input; this small normalization lets later memory and value passes
// treat the common block-local repeated-definition case as SSA without
// inventing phis or changing cross-block semantics.
func SplitBlockLocalDefs(f *ir.Function) bool {
	changed := false
	for _, b := range f.Blocks {
		defs := make(map[uint32]int)
		firstDef := make(map[uint32]int)
		for i := range b.Ins {
			ins := &b.Ins[i]
			if ins.To.IsTmp() {
				defs[ins.To.Val]++
				if _, ok := firstDef[ins.To.Val]; !ok {
					firstDef[ins.To.Val] = i
				}
			}
		}

		candidates := make(map[uint32]bool)
		for t, n := range defs {
			if n < 2 || f.Temps[t].NDef != uint32(n) {
				continue
			}
			allUseHere := true
			for _, use := range f.Temps[t].Uses {
				if use.Kind != ir.UIns || use.Ins == nil {
					allUseHere = false
					break
				}
				found := false
				for i := range b.Ins {
					if use.Ins == &b.Ins[i] {
						found = true
						break
					}
				}
				if !found {
					allUseHere = false
					break
				}
			}
			if !allUseHere {
				continue
			}

			// A use before the first definition would require an incoming
			// value or a loop phi, so leave that temporary alone.
			ok := true
			for _, use := range f.Temps[t].Uses {
				useIndex := -1
				for i := range b.Ins {
					if use.Ins == &b.Ins[i] {
						useIndex = i
						break
					}
				}
				if useIndex < firstDef[t] {
					ok = false
					break
				}
			}
			if ok {
				candidates[t] = true
			}
		}
		if len(candidates) == 0 {
			continue
		}

		rename := make(map[uint32]ir.Ref)
		for i := range b.Ins {
			ins := &b.Ins[i]
			for n := range ins.Arg {
				if ins.Arg[n].IsTmp() {
					if r, ok := rename[ins.Arg[n].Val]; ok {
						ins.Arg[n] = r
					}
				}
			}
			if ins.To.IsTmp() && candidates[ins.To.Val] {
				old := ins.To
				fresh := f.NewTmp("split", ins.Cls)
				ins.To = fresh
				rename[old.Val] = fresh
				changed = true
			}
		}
		if b.Jmp.Arg.IsTmp() {
			if r, ok := rename[b.Jmp.Arg.Val]; ok {
				b.Jmp.Arg = r
			}
		}
	}

	if changed {
		analysis.FillUse(f)
		analysis.Liveness(f)
	}
	return changed
}
