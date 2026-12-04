package arm64

import (
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// Simplify performs ARM64-specific peephole optimizations.
//
// It uses Temporary.Def/NUse, so analysis.FillUse must have run first
// (analysis.SSA and analysis.Prepare both do this). Removed multiplication
// instructions are changed to Onop and removed later by DCE.
func (t *ARM64Target) Simplify(f *ir.Function) {
	for _, b := range f.Blocks {
		for i := range b.Ins {
			ins := &b.Ins[i]

			// 1. madd fusion: dst = (a * b) + c
			if ins.Op == ir.Oadd && !ins.Cls.IsFloat() {
				for n := 0; n < 2; n++ {
					arg := ins.Arg[n]
					other := ins.Arg[1-n]

					if !arg.IsTmp() || !other.IsTmp() {
						continue
					}

					def := f.Temps[arg.Val].Def
					if def != nil && def.Op == ir.Omul && def.Cls == ins.Cls {
						a, b_op := def.Arg[0], def.Arg[1]

						if a.IsTmp() && b_op.IsTmp() && f.Temps[arg.Val].NUse == 1 {
							ins.Op = ir.Omadd
							ins.Arg[0] = a
							ins.Arg[1] = b_op
							ins.Arg[2] = other
							def.Op = ir.Onop
							break
						}
					}
				}
			}

			// 2. msub fusion: dst = c - (a * b)
			if ins.Op == ir.Osub && !ins.Cls.IsFloat() {
				arg0, arg1 := ins.Arg[0], ins.Arg[1]
				if arg0.IsTmp() && arg1.IsTmp() {
					def := f.Temps[arg1.Val].Def
					if def != nil && def.Op == ir.Omul && def.Cls == ins.Cls {
						a, b_op := def.Arg[0], def.Arg[1]
						if a.IsTmp() && b_op.IsTmp() && f.Temps[arg1.Val].NUse == 1 {
							ins.Op = ir.Omsub
							ins.Arg[0] = a
							ins.Arg[1] = b_op
							ins.Arg[2] = arg0 // c
							def.Op = ir.Onop
						}
					}
				}
			}
		}

		// 3. Address folding.
		//
		// A common pattern is:
		//   %addr =l add %base, 8
		//   %v =w loadw %addr
		// Fold the constant into the memory instruction:
		//   %v =w loadw %base+8
		// The add becomes a NOP and DCE removes it.
		t.foldAddresses(b, f)
	}
}

// foldAddresses folds a same-block "%addr = add %base, constant" into each
// load/store that uses it. It only fires when the add has a single use, so it
// cannot invalidate other consumers.
func (t *ARM64Target) foldAddresses(b *ir.Block, f *ir.Function) {
	for i := range b.Ins {
		ins := &b.Ins[i]
		addrIdx := memoryAddrIndex(ins.Op)
		if addrIdx < 0 {
			continue
		}
		addr := ins.Arg[addrIdx]
		if !addr.IsTmp() {
			continue
		}
		def := f.Temps[addr.Val].Def
		if def == nil || def.Op != ir.Oadd || def.Cls != ir.Kl {
			continue
		}
		if f.Temps[addr.Val].NUse != 1 {
			continue
		}
		defIdx := -1
		for k := 0; k < i; k++ {
			if &b.Ins[k] == def {
				defIdx = k
				break
			}
		}
		if defIdx < 0 {
			continue
		}

		a0, a1 := def.Arg[0], def.Arg[1]
		var base ir.Ref
		var off int64
		if isConstRef(a0) && !isConstRef(a1) {
			base, off = a1, constValue(f, a0)
		} else if isConstRef(a1) && !isConstRef(a0) {
			base, off = a0, constValue(f, a1)
		} else {
			continue
		}
		if off < -1<<31 || off > 1<<31-1 {
			continue
		}
		ins.Arg[addrIdx] = base
		ins.Off += int32(off)
		def.Op = ir.Onop
	}
}

// memoryAddrIndex returns 0 for a load address, 1 for a store address, and
// -1 for every non-memory instruction.
func memoryAddrIndex(op ir.Opcode) int {
	switch op {
	case ir.Oload, ir.Oloadsb, ir.Oloadub, ir.Oloadsh, ir.Oloaduh,
		ir.Oloadsw, ir.Oloaduw:
		return 0
	case ir.Ostoreb, ir.Ostoreh, ir.Ostorew, ir.Ostorel, ir.Ostores, ir.Ostored:
		return 1
	}
	return -1
}

func isConstRef(r ir.Ref) bool {
	return r.Kind == ir.RCon || r.Kind == ir.RInt
}

func constValue(f *ir.Function, r ir.Ref) int64 {
	if r.Kind == ir.RInt {
		return int64(int32(r.Val))
	}
	return int64(f.Constants[r.Val].Val)
}
