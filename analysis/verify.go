package analysis

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/ir"
)

// IsSSA reports whether the function's temporaries have at most one
// definition. The backend accepts some non-SSA input (for example spill1.ssa),
// so callers can use this to decide whether strict SSA verification applies.
func IsSSA(f *ir.Function) bool {
	defs := make([]int, f.NTmp)
	for _, b := range f.Blocks {
		for _, p := range b.Phis {
			if p.To.IsTmp() && p.To.Val >= 64 {
				defs[p.To.Val]++
			}
		}
		for _, ins := range b.Ins {
			if ins.To.IsTmp() && ins.To.Val >= 64 {
				defs[ins.To.Val]++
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
	if f == nil {
		return fmt.Errorf("nil function")
	}
	if f.Start == nil {
		return fmt.Errorf("function %s has no entry block", f.Name)
	}

	blocks := make(map[*ir.Block]bool, len(f.Blocks))
	for _, b := range f.Blocks {
		if b == nil {
			return fmt.Errorf("function %s contains a nil block", f.Name)
		}
		if blocks[b] {
			return fmt.Errorf("function %s contains duplicate block @%s", f.Name, b.Name)
		}
		blocks[b] = true
	}
	if !blocks[f.Start] {
		return fmt.Errorf("entry block @%s is not present in function %s", f.Start.Name, f.Name)
	}

	for _, b := range f.Blocks {
		for _, p := range b.Phis {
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
			for i, pred := range p.Blks {
				if pred == nil || !blocks[pred] {
					return fmt.Errorf("@%s phi %%%d has invalid predecessor %d", b.Name, p.To.Val, i)
				}
				if pred.S1 != b && pred.S2 != b {
					return fmt.Errorf("@%s phi %%%d predecessor @%s does not branch to @%s",
						b.Name, p.To.Val, pred.Name, b.Name)
				}
				if err := verifyRef(f, p.Args[i], b, "phi argument"); err != nil {
					return err
				}
			}
		}

		for _, ins := range b.Ins {
			if ins.To.IsTmp() && ins.To.Val >= f.NTmp {
				return fmt.Errorf("@%s %s defines out-of-range temporary %%%d", b.Name, ins.Op, ins.To.Val)
			}
			for _, arg := range ins.Arg {
				if err := verifyRef(f, arg, b, "operand"); err != nil {
					return err
				}
			}
		}
		if b.Jmp.Arg.IsTmp() && b.Jmp.Arg.Val >= f.NTmp {
			return fmt.Errorf("@%s jump uses out-of-range temporary %%%d", b.Name, b.Jmp.Arg.Val)
		}
		if err := verifyRef(f, b.Jmp.Arg, b, "jump operand"); err != nil {
			return err
		}

		switch b.Jmp.Type {
		case ir.Jjmp:
			// A nil successor is the internal epilogue marker produced by
			// return lowering. A non-nil successor must be a real block.
			if b.S1 != nil && !blocks[b.S1] {
				return fmt.Errorf("@%s has an invalid unconditional successor", b.Name)
			}
		case ir.Jjnz:
			if b.S1 == nil || b.S2 == nil || !blocks[b.S1] || !blocks[b.S2] {
				return fmt.Errorf("@%s has invalid conditional successors", b.Name)
			}
		case ir.Jret, ir.Jretw, ir.Jretl, ir.Jrets, ir.Jretd, ir.Jretc:
			// Return terminators have no successors.
		case ir.Jxxx:
			return fmt.Errorf("@%s has no terminator", b.Name)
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

// VerifySSA checks two basic SSA rules:
//
//  1. No temporary is defined more than once.
//  2. Every use is dominated by its definition block.
//
// Physical registers (IDs below 64) are skipped.
func VerifySSA(f *ir.Function) error {
	defs := make([]int, f.NTmp)
	defBlock := make([]*ir.Block, f.NTmp)
	for _, b := range f.Blocks {
		for _, p := range b.Phis {
			if p.To.IsTmp() && p.To.Val >= 64 {
				defs[p.To.Val]++
				if defBlock[p.To.Val] == nil {
					defBlock[p.To.Val] = b
				}
			}
		}
		for i := range b.Ins {
			ins := &b.Ins[i]
			if ins.To.IsTmp() && ins.To.Val >= 64 {
				defs[ins.To.Val]++
				if defBlock[ins.To.Val] == nil {
					defBlock[ins.To.Val] = b
				}
			}
		}
	}

	for t, count := range defs {
		if t >= 64 && count > 1 {
			return fmt.Errorf("temporary %%%d defined %d times (SSA requires exactly one definition)", t, count)
		}
	}

	for _, b := range f.Blocks {
		for _, p := range b.Phis {
			for i, arg := range p.Args {
				pred := b
				if i < len(p.Blks) {
					pred = p.Blks[i]
				}
				if err := checkEdgeUse(arg, pred, defBlock); err != nil {
					return fmt.Errorf("phi in @%s: %w", b.Name, err)
				}
			}
		}
		for i := range b.Ins {
			ins := &b.Ins[i]
			for _, arg := range ins.Arg {
				if err := checkUse(f, arg, b, defBlock); err != nil {
					return fmt.Errorf("instruction %s in @%s: %w", ins.Op, b.Name, err)
				}
			}
		}
		if err := checkUse(f, b.Jmp.Arg, b, defBlock); err != nil {
			return fmt.Errorf("jump in @%s: %w", b.Name, err)
		}
	}
	return nil
}

func checkUse(f *ir.Function, r ir.Ref, useBlock *ir.Block, defBlock []*ir.Block) error {
	if !r.IsTmp() || r.Val < 64 {
		return nil
	}
	def := defBlock[r.Val]
	if def == nil {
		return fmt.Errorf("temporary %%%d is used but never defined", r.Val)
	}
	if !IsDom(def, useBlock) {
		return fmt.Errorf("use of %%%d in @%s is not dominated by its definition in @%s",
			r.Val, useBlock.Name, def.Name)
	}
	return nil
}

// checkEdgeUse verifies a phi argument on a specific predecessor edge. The
// defining block must dominate the predecessor block, not the phi block.
func checkEdgeUse(r ir.Ref, pred *ir.Block, defBlock []*ir.Block) error {
	if !r.IsTmp() || r.Val < 64 {
		return nil
	}
	def := defBlock[r.Val]
	if def == nil {
		return fmt.Errorf("temporary %%%d is used but never defined", r.Val)
	}
	if def != pred && !IsDom(def, pred) {
		return fmt.Errorf("phi argument %%%d from @%s is not dominated by its definition in @%s",
			r.Val, pred.Name, def.Name)
	}
	return nil
}
