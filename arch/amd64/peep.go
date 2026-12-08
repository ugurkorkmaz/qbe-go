package amd64

import (
	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// foldAddresses turns
//
//	%off =l mul %idx, scale
//	%addr =l add %base, %off
//
// into an Oaddr instruction implementing base + index*scale. The x86
// emitter then emits a single leaq instead of imul + add.
func (t *AMD64Target) foldAddresses(f *ir.Function) {
	analysis.FillUse(f)
	for _, b := range f.Blocks {
		defs := make(map[uint32]*ir.Instruction)
		for i := range b.Ins {
			ins := &b.Ins[i]
			if ins.Op == ir.Oadd && ins.To.IsTmp() {
				var off, base ir.Ref
				if ins.Arg[0].IsTmp() && defs[ins.Arg[0].Val] != nil {
					off, base = ins.Arg[0], ins.Arg[1]
				} else if ins.Arg[1].IsTmp() && defs[ins.Arg[1].Val] != nil {
					off, base = ins.Arg[1], ins.Arg[0]
				}
				if off.IsTmp() && base.IsTmp() && f.Temps[off.Val].NUse == 1 {
					mul := defs[off.Val]
					if mul != nil && mul.Op == ir.Omul && mul.Cls == ir.Kl {
						scale, index, ok := addressScale(mul, f)
						if ok && index.IsTmp() && f.Temps[index.Val].Cls == ir.Kl &&
							f.Temps[base.Val].Cls == ir.Kl && index.Val != off.Val {
							ins.Op = ir.Oaddr
							ins.Arg[0] = base
							ins.Arg[1] = index
							ins.Arg[2] = ir.NewInt(int32(scale))
							ins.Off = 0
							mul.Op = ir.Onop
							mul.To = ir.Undef
							mul.Arg = [3]ir.Ref{}
						}
					}
				}
			}
			if ins.To.IsTmp() {
				defs[ins.To.Val] = ins
			}
		}
	}
	analysis.FillUse(f)
}

func addressScale(mul *ir.Instruction, f *ir.Function) (int64, ir.Ref, bool) {
	if scale, ok := addressConst(mul.Arg[0], f); ok {
		return scale, mul.Arg[1], true
	}
	if scale, ok := addressConst(mul.Arg[1], f); ok {
		return scale, mul.Arg[0], true
	}
	return 0, ir.Undef, false
}

func addressConst(r ir.Ref, f *ir.Function) (int64, bool) {
	switch r.Kind {
	case ir.RInt:
		v := int64(int32(r.Val))
		switch v {
		case 1, 2, 4, 8:
			return v, true
		}
	case ir.RCon:
		v := int64(f.Constants[r.Val].Val)
		switch v {
		case 1, 2, 4, 8:
			return v, true
		}
	}
	return 0, false
}
