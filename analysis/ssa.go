package analysis

import (
	"github.com/ugurkorkmaz/qbe-go/ir"
	"github.com/ugurkorkmaz/qbe-go/util"
)

// Prepare rebuilds the standard analyses for IR that is already in SSA form
// (for example, IR produced by the text parser with explicit phi nodes).
// Unlike SSA, it does not rename temporaries or insert phis.
func Prepare(f *ir.Function) {
	FillPreds(f)
	FillRPO(f)
	FillDom(f)
	FillFron(f)
	Liveness(f)
	FillUse(f)
}

// SSA performs the Static Single Assignment construction.
func SSA(f *ir.Function) {
	FillPreds(f)
	FillRPO(f)
	FillDom(f)
	FillFron(f)
	Liveness(f)
	FillUse(f)

	insertPhis(f)
	rename(f)
	FillUse(f)
	// Renaming creates new temporaries, so all liveness information
	// computed before insertPhis/rename is stale. Consumers such as DCE
	// rely on b.In/b.Out being expressed in terms of the final SSA
	// temporaries.
	Liveness(f)
}

// FillUse rebuilds the use/def lists on every temporary. Optimizations use
// these lists to answer questions such as "does this value have exactly one
// use?" without scanning the whole function again.
func FillUse(f *ir.Function) {
	for i := range f.Temps {
		// Reuse the backing array across passes that rebuild use lists.
		// Clearing keeps stale instruction pointers from being retained.
		clear(f.Temps[i].Uses)
		f.Temps[i].Uses = f.Temps[i].Uses[:0]
		f.Temps[i].Def = nil
		f.Temps[i].NUse = 0
		f.Temps[i].NDef = 0
	}

	for _, b := range f.Blocks {
		for _, p := range b.Phis {
			if p.To.IsTmp() {
				f.Temps[p.To.Val].NDef++
			}
			for _, arg := range p.Args {
				if arg.IsTmp() {
					f.Temps[arg.Val].NUse++
					f.Temps[arg.Val].Uses = append(f.Temps[arg.Val].Uses, ir.Use{
						Kind: ir.UPhi,
						Bid:  b.Id,
						Phi:  p,
					})
				}
			}
		}
		for i := range b.Ins {
			ins := &b.Ins[i]
			if ins.To.IsTmp() {
				f.Temps[ins.To.Val].Def = ins
				f.Temps[ins.To.Val].NDef++
			}
			for _, arg := range ins.Arg {
				if arg.IsTmp() {
					f.Temps[arg.Val].NUse++
					f.Temps[arg.Val].Uses = append(f.Temps[arg.Val].Uses, ir.Use{
						Kind: ir.UIns,
						Bid:  b.Id,
						Ins:  ins,
					})
				}
			}
		}
		if b.Jmp.Arg.IsTmp() {
			f.Temps[b.Jmp.Arg.Val].NUse++
			f.Temps[b.Jmp.Arg.Val].Uses = append(f.Temps[b.Jmp.Arg.Val].Uses, ir.Use{
				Kind: ir.UJmp,
				Bid:  b.Id,
			})
		}
	}
}

// insertPhis places phi nodes at dominance frontiers.
//
// The classic example is a diamond:
//
//	  @start
//	  /    \
//	@then  @else
//	  \    /
//	  @merge
//
// If both branches define the same source variable, @merge needs a phi that
// selects the value from the branch that was actually taken.
//
// This pass is "pruned": it only inserts a phi when the value is live at the
// frontier (df.In.Has(t)). That avoids many useless phis.
func insertPhis(f *ir.Function) {
	selected := make(map[uint32]bool, f.NTmp)
	for t := uint32(0); t < f.NTmp; t++ {
		selected[t] = true
	}
	insertPhisFor(f, selected)
}

// insertPhisFor inserts phis only for the selected temporary IDs. Existing
// phis are left untouched, which allows promotion passes to reconstruct SSA
// for new variables without renaming an already-SSA function.
func insertPhisFor(f *ir.Function, selected map[uint32]bool) {
	defs := make([]util.BitSet, f.NTmp)
	for t := uint32(0); t < f.NTmp; t++ {
		defs[t] = util.NewBitSet(f.NBlk)
	}

	for _, b := range f.Blocks {
		for _, ins := range b.Ins {
			if ins.To.IsTmp() {
				defs[ins.To.Val].Set(b.Id)
			}
		}
		for _, p := range b.Phis {
			if p.To.IsTmp() {
				defs[p.To.Val].Set(b.Id)
			}
		}
	}

	for t := uint32(0); t < f.NTmp; t++ {
		if !selected[t] {
			continue
		}
		worklist := []uint32{}
		for bId := uint32(0); bId < f.NBlk; bId++ {
			if defs[t].Has(bId) {
				worklist = append(worklist, bId)
			}
		}

		addedPhi := util.NewBitSet(f.NBlk)
		for len(worklist) > 0 {
			nId := worklist[0]
			worklist = worklist[1:]

			n := f.Blocks[nId]
			for _, df := range n.Fron {
				if !addedPhi.Has(df.Id) {
					if df.In.Has(t) {
						df.Phis = append(df.Phis, &ir.Phi{
							To:  ir.NewTmp(t),
							Cls: f.Temps[t].Cls,
						})
						addedPhi.Set(df.Id)
						if !defs[t].Has(df.Id) {
							worklist = append(worklist, df.Id)
						}
					}
				}
			}
		}
	}
}

// rename gives every definition a fresh temporary and rewrites uses to the
// most recent definition on the dominator-tree path.
//
// It keeps one stack per original temporary. A definition pushes a new name;
// a use looks at the top of the stack. Leaving a block restores the stack
// heights from before the block, which is what makes the walk safe.
//
// Example:
//
//	%x = add %a, 1
//	%x = add %x, 2
//
// becomes:
//
//	%x1 = add %a, 1
//	%x2 = add %x1, 2
func rename(f *ir.Function) {
	oldNTmp := f.NTmp
	stacks := make([][]ir.Ref, oldNTmp)
	newToOld := make(map[uint32]uint32, oldNTmp)
	for t := uint32(0); t < oldNTmp; t++ {
		newToOld[t] = t
	}

	// Save only the stacks modified in the current block. A full height
	// snapshot per block is O(blocks*temps), which dominates SSA construction
	// on large legacy inputs.
	marks := make([]uint32, oldNTmp)
	var stamp uint32
	type savedHeight struct {
		t uint32
		n int
	}

	var walk func(b *ir.Block)
	walk = func(b *ir.Block) {
		stamp++
		if stamp == 0 {
			clear(marks)
			stamp = 1
		}
		var saved []savedHeight
		save := func(t uint32) {
			if t >= uint32(len(marks)) || marks[t] == stamp {
				return
			}
			marks[t] = stamp
			saved = append(saved, savedHeight{t: t, n: len(stacks[t])})
		}

		for _, p := range b.Phis {
			oldReg := newToOld[p.To.Val]
			newReg := f.NewTmp(f.Temps[oldReg].Name, p.Cls)
			p.To = newReg
			newToOld[newReg.Val] = oldReg
			save(oldReg)
			stacks[oldReg] = append(stacks[oldReg], newReg)
		}

		for i := range b.Ins {
			ins := &b.Ins[i]
			for n := 0; n < 3; n++ {
				if ins.Arg[n].IsTmp() {
					tid := newToOld[ins.Arg[n].Val]
					if len(stacks[tid]) > 0 {
						ins.Arg[n] = stacks[tid][len(stacks[tid])-1]
					}
				}
			}
			if ins.To.IsTmp() {
				oldReg := newToOld[ins.To.Val]
				newReg := f.NewTmp(f.Temps[oldReg].Name, resultClass(ins.Op, ins.Cls))
				ins.To = newReg
				newToOld[newReg.Val] = oldReg
				save(oldReg)
				stacks[oldReg] = append(stacks[oldReg], newReg)
			}
		}

		if b.Jmp.Arg.IsTmp() {
			tid := newToOld[b.Jmp.Arg.Val]
			if len(stacks[tid]) > 0 {
				b.Jmp.Arg = stacks[tid][len(stacks[tid])-1]
			}
		}

		// Update Succ Phis
		succs := []*ir.Block{b.S1}
		if b.S2 != nil && b.S2 != b.S1 {
			succs = append(succs, b.S2)
		}
		for _, s := range succs {
			if s == nil {
				continue
			}
			for _, p := range s.Phis {
				origTid := newToOld[p.To.Val]
				arg := ir.Undef
				if len(stacks[origTid]) > 0 {
					arg = stacks[origTid][len(stacks[origTid])-1]
				}
				p.Args = append(p.Args, arg)
				p.Blks = append(p.Blks, b)
			}
		}

		for s := b.Dom; s != nil; s = s.DLink {
			walk(s)
		}

		for i := len(saved) - 1; i >= 0; i-- {
			stacks[saved[i].t] = stacks[saved[i].t][:saved[i].n]
		}
	}

	walk(f.Start)
}

// resultClass returns the class of an instruction's result. Comparisons
// carry the operand class in ins.Cls for emission, but always produce a word.
func resultClass(op ir.Opcode, cls ir.Class) ir.Class {
	switch op {
	case ir.Oceqw, ir.Ocnew, ir.Ocsltw, ir.Ocslew, ir.Ocsgtw, ir.Ocsgew,
		ir.Ocugew, ir.Ocugtw, ir.Oculew, ir.Ocultw,
		ir.Oceql, ir.Ocnel, ir.Ocsltl, ir.Ocslel, ir.Ocsgtl, ir.Ocsgel,
		ir.Ocugel, ir.Ocugtl, ir.Oculel, ir.Ocultl,
		ir.Oceqs, ir.Ocnes, ir.Oclts, ir.Ocles, ir.Ocgts, ir.Ocges,
		ir.Ocos, ir.Ocuos,
		ir.Oceqd, ir.Ocned, ir.Ocltd, ir.Ocled, ir.Ocgtd, ir.Ocged,
		ir.Ocod, ir.Ocuod:
		return ir.Kw
	}
	return cls
}

// SSAForTemps inserts phis and renames only the selected temporary IDs. It is
// used by late promotion passes that introduce a new SSA variable into an
// already-SSA function. Existing phis and temporaries are preserved.
func SSAForTemps(f *ir.Function, temps []uint32) {
	if len(temps) == 0 {
		return
	}
	selected := make(map[uint32]bool, len(temps))
	for _, t := range temps {
		selected[t] = true
	}
	FillPreds(f)
	FillRPO(f)
	FillDom(f)
	FillFron(f)
	Liveness(f)
	FillUse(f)
	insertPhisFor(f, selected)
	renameFor(f, selected)
	FillUse(f)
	Liveness(f)
}

func renameFor(f *ir.Function, selected map[uint32]bool) {
	stacks := make(map[uint32][]ir.Ref)
	newToOld := make(map[uint32]uint32)

	var walk func(b *ir.Block)
	walk = func(b *ir.Block) {
		heights := make(map[uint32]int, len(selected))
		for t := range selected {
			heights[t] = len(stacks[t])
		}

		for _, p := range b.Phis {
			old := p.To.Val
			if mapped, ok := newToOld[old]; ok {
				old = mapped
			}
			if !selected[old] {
				continue
			}
			fresh := f.NewTmp(f.Temps[old].Name, p.Cls)
			p.To = fresh
			newToOld[fresh.Val] = old
			stacks[old] = append(stacks[old], fresh)
		}

		rewrite := func(r ir.Ref) ir.Ref {
			if !r.IsTmp() {
				return r
			}
			old := r.Val
			if mapped, ok := newToOld[old]; ok {
				old = mapped
			}
			if !selected[old] || len(stacks[old]) == 0 {
				return r
			}
			return stacks[old][len(stacks[old])-1]
		}

		for i := range b.Ins {
			ins := &b.Ins[i]
			for n := range ins.Arg {
				ins.Arg[n] = rewrite(ins.Arg[n])
			}
			if ins.To.IsTmp() {
				old := ins.To.Val
				if selected[old] {
					fresh := f.NewTmp(f.Temps[old].Name, resultClass(ins.Op, ins.Cls))
					ins.To = fresh
					newToOld[fresh.Val] = old
					stacks[old] = append(stacks[old], fresh)
				}
			}
		}

		succs := []*ir.Block{b.S1}
		if b.S2 != nil && b.S2 != b.S1 {
			succs = append(succs, b.S2)
		}
		for _, s := range succs {
			if s == nil {
				continue
			}
			for _, p := range s.Phis {
				old := p.To.Val
				if mapped, ok := newToOld[old]; ok {
					old = mapped
				}
				if !selected[old] {
					continue
				}
				arg := ir.Undef
				if len(stacks[old]) > 0 {
					arg = stacks[old][len(stacks[old])-1]
				}
				p.Args = append(p.Args, arg)
				p.Blks = append(p.Blks, b)
			}
		}

		for s := b.Dom; s != nil; s = s.DLink {
			walk(s)
		}
		for t, h := range heights {
			stacks[t] = stacks[t][:h]
		}
	}
	walk(f.Start)
}
