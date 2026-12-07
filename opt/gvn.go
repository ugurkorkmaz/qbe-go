package opt

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// GVN performs scoped global value numbering over the dominator tree.
//
// If two instructions in the same dominating scope compute the same
// expression, the second one is replaced by the first result. Example:
//
//	%a =w add %x, %y
//	%b =w add %x, %y   // redundant; %b can be replaced by %a
//
// The walk enters a block, adds its expressions, recurses into dominated
// blocks, then removes the block-local entries again. This prevents values
// from sibling branches from being considered available.
func GVN(f *ir.Function) {
	if f.Start == nil {
		return
	}

	// Map from value expression to its canonical temporary. Struct keys avoid
	// building a formatted string for every instruction.
	nins := 0
	for _, b := range f.Blocks {
		nins += len(b.Ins)
	}
	valueTable := make(map[gvnKey]ir.Ref, nins)
	phiTable := make(map[string]ir.Ref)
	// Map from temporary to its canonical replacement
	replacements := make([]ir.Ref, f.NTmp)
	for i := range replacements {
		replacements[i] = ir.Ref{Kind: ir.RTmp, Val: uint32(i)}
	}
	alias := newMemoryAlias(f)
	memoryIn := make(map[*ir.Block]map[memKey]ir.Ref)
	if analysis.IsSSA(f) {
		memoryIn = alias.memoryIn(f)
	}

	// We process blocks in Dominator Tree order (DFS). Pure expressions keep
	// dominator scoping; memory facts are computed by available-load dataflow
	// for SSA input. Non-SSA input falls back to block-local memory CSE.
	//
	// Scope stacks are shared across the recursion: a block appends new keys,
	// then truncates back to its start on exit.
	var valueScope []gvnKey
	var phiScope []string
	var walk func(b *ir.Block)
	walk = func(b *ir.Block) {
		mem := cloneMem(memoryIn[b])
		valueStart := len(valueScope)
		phiStart := len(phiScope)

		addValue := func(expr gvnKey, val ir.Ref) {
			if _, exists := valueTable[expr]; !exists {
				valueTable[expr] = val
				valueScope = append(valueScope, expr)
			}
		}
		addPhi := func(expr string, val ir.Ref) {
			if _, exists := phiTable[expr]; !exists {
				phiTable[expr] = val
				phiScope = append(phiScope, expr)
			}
		}

		// 1. Process Phis
		for _, p := range b.Phis {
			expr := formatPhiExpr(p, replacements)
			if canonical, ok := phiTable[expr]; ok {
				replacements[p.To.Val] = canonical
			} else {
				addPhi(expr, p.To)
			}
		}

		// 2. Process Instructions
		newIns := make([]ir.Instruction, 0, len(b.Ins))
		for i := range b.Ins {
			ins := &b.Ins[i]
			// Replace arguments first
			for n := 0; n < 3; n++ {
				if ins.Arg[n].IsTmp() {
					ins.Arg[n] = replacements[ins.Arg[n].Val]
				}
			}

			if ins.Op == ir.Onop {
				continue
			}

			if clobbersAllMemory(ins.Op) {
				clobberAll(mem)
			}
			if isStore(ins.Op) {
				if root, off, width, ok := alias.storeLoc(ins); ok {
					alias.clobberStore(mem, root, off, width)
				} else {
					clobberAll(mem)
				}
			}

			// CSE pure expressions.
			if !ins.To.IsUndef() && !ins.HasSideEffects() && !isMemoryRead(ins.Op) {
				expr := formatInsKey(ins)
				if canonical, ok := valueTable[expr]; ok {
					replacements[ins.To.Val] = canonical
					continue // redundant instruction
				}
				addValue(expr, ins.To)
			}

			// CSE loads after the alias analysis above has processed any
			// clobbering effects earlier in the block.
			if isMemoryRead(ins.Op) {
				if key, ok := alias.loadKey(ins); ok {
					if canonical, ok := mem[key]; ok {
						replacements[ins.To.Val] = canonical
						continue
					}
					mem[key] = ins.To
				}
			}
			newIns = append(newIns, *ins)
		}
		b.Ins = newIns

		// 3. Recurse down Dom Tree.
		for s := b.Dom; s != nil; s = s.DLink {
			walk(s)
		}

		// 4. Leave Scope: Remove entries added in this block
		for _, key := range valueScope[valueStart:] {
			delete(valueTable, key)
		}
		valueScope = valueScope[:valueStart]
		for _, key := range phiScope[phiStart:] {
			delete(phiTable, key)
		}
		phiScope = phiScope[:phiStart]
	}

	walk(f.Start)

	// Finally, update Jump arguments and Phis
	for _, b := range f.Blocks {
		if b.Jmp.Arg.IsTmp() {
			b.Jmp.Arg = replacements[b.Jmp.Arg.Val]
		}
		for _, p := range b.Phis {
			for i := range p.Args {
				if p.Args[i].IsTmp() {
					p.Args[i] = replacements[p.Args[i].Val]
				}
			}
		}
	}
}

// gvnKey is a comparable instruction-expression key. Using a struct instead
// of a formatted string keeps CSE off the allocation path.
type gvnKey struct {
	op     ir.Opcode
	cls    ir.Class
	a1, a2 ir.Ref
	a3     ir.Ref
}

// formatInsKey builds a stable key for an instruction expression.
// Commutative operations normalize operand order so add(a,b) and add(b,a)
// receive the same key.
func formatInsKey(ins *ir.Instruction) gvnKey {
	// Commutative ops should normalize argument order
	a1, a2, a3 := ins.Arg[0], ins.Arg[1], ins.Arg[2]
	if isCommutative(ins.Op) && a1.Val > a2.Val {
		a1, a2 = a2, a1
	}
	return gvnKey{op: ins.Op, cls: ins.Cls, a1: a1, a2: a2, a3: a3}
}

// formatPhiExpr builds a key for a phi. Phi identity includes the argument
// blocks, so equal argument lists from different control-flow edges are not
// merged incorrectly.
func formatPhiExpr(p *ir.Phi, replacements []ir.Ref) string {
	// Normalizing Phis is harder, but a simple version is to just
	// use 'phi' + sorted args if we don't care about block order (we do, usually)
	// For now, Phis are only redundant if they are identical including blocks.
	return fmt.Sprintf("phi:%d:%v:%v", p.Cls, p.Args, p.Blks)
}

// isMemoryRead reports whether an opcode reads memory. GVN does not CSE these
// until the backend has a proper alias analysis.
func isMemoryRead(op ir.Opcode) bool {
	switch op {
	case ir.Oload, ir.Oloadsb, ir.Oloadub, ir.Oloadsh, ir.Oloaduh,
		ir.Oloadsw, ir.Oloaduw:
		return true
	}
	return false
}

func isCommutative(op ir.Opcode) bool {
	switch op {
	case ir.Oadd, ir.Omul, ir.Oand, ir.Oor, ir.Oxor, ir.Oceqw, ir.Oceql:
		return true
	}
	return false
}
