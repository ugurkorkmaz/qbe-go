package amd64

import (
	"fmt"
	"strings"

	"github.com/ugurkorkmaz/qbe-go/ir"
)

func (t *AMD64Target) intOperand(r ir.Ref, cls ir.Class, f *ir.Function, scratch string) string {
	switch r.Kind {
	case ir.RInt:
		return fmt.Sprintf("$%d", int32(r.Val))
	case ir.RCon:
		val := int64(f.Constants[r.Val].Val)
		if cls == ir.Kl && (val < -2147483648 || val > 2147483647) {
			if f.Constants[r.Val].Val <= 0xffffffff {
				fmt.Fprintf(t.w(), "\tmovl $%d, %s\n", uint32(val), reg32(scratch))
			} else {
				fmt.Fprintf(t.w(), "\tmovabsq $%d, %s\n", f.Constants[r.Val].Val, scratch)
			}
			return scratch
		}
		if cls == ir.Kl {
			return fmt.Sprintf("$%d", val)
		}
		return fmt.Sprintf("$%d", int32(val))
	case ir.RSym:
		t.emitSymAddr(scratch64(scratch), t.formatRef(r, ir.Kl, f))
		return scratch
	case ir.RFrame, ir.RSlot, ir.RArg:
		fmt.Fprintf(t.w(), "\tleaq %s, %s\n", t.addr(r, 0, f), scratch64(scratch))
		return scratch
	}
	return t.formatRef(r, cls, f)
}

// intRegOperand is like intOperand but guarantees a register result, which
// is required by instructions such as movd/movq and cvtsi2*.
func (t *AMD64Target) intRegOperand(r ir.Ref, cls ir.Class, f *ir.Function, scratch string) string {
	src := t.intOperand(r, cls, f, scratch)
	if strings.HasPrefix(src, "$") {
		dst := scratch
		if cls == ir.Kw || cls == ir.Kb || cls == ir.Kh {
			dst = reg32(scratch)
		}
		fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", t.suffix(cls), src, dst)
		return dst
	}
	return src
}

func (t *AMD64Target) floatOperand(r ir.Ref, cls ir.Class, f *ir.Function, scratch string) string {
	switch r.Kind {
	case ir.RReg:
		if r.Val >= XMM0 {
			return t.formatRef(r, cls, f)
		}
	case ir.RCon:
		t.loadFloatConst(f.Constants[r.Val].Val, cls, scratch, f)
		return scratch
	case ir.RInt:
		t.loadFloatConst(uint64(int32(r.Val)), cls, scratch, f)
		return scratch
	}
	t.fail("amd64: expected a floating-point register, got %v", r.Kind)
	return scratch
}

func scratch64(name string) string {
	switch name {
	case "%r11d":
		return "%r11"
	case "%eax":
		return "%rax"
	}
	return name
}

func reg32(name string) string {
	switch name {
	case "%r11":
		return "%r11d"
	case "%rax":
		return "%eax"
	}
	return name
}

func (t *AMD64Target) loadFloatConst(val uint64, cls ir.Class, scratch string, f *ir.Function) {
	if val == 0 {
		if cls == ir.Ks {
			fmt.Fprintf(t.w(), "\txorps %s, %s\n", scratch, scratch)
		} else {
			fmt.Fprintf(t.w(), "\txorpd %s, %s\n", scratch, scratch)
		}
		return
	}
	label := t.floatConstLabel(val, cls, f)
	if cls == ir.Ks {
		fmt.Fprintf(t.w(), "\tmovss %s(%%rip), %s\n", label, scratch)
		return
	}
	fmt.Fprintf(t.w(), "\tmovsd %s(%%rip), %s\n", label, scratch)
}

func (t *AMD64Target) floatConstLabel(val uint64, cls ir.Class, f *ir.Function) string {
	if t.fpConsts == nil {
		t.fpConsts = make(map[fpConstKey]string)
	}
	key := fpConstKey{val: val, cls: cls}
	if label, ok := t.fpConsts[key]; ok {
		return label
	}
	label := fmt.Sprintf(".L%s_fp%d", f.Name, t.fpSeq)
	t.fpSeq++
	t.fpConsts[key] = label
	t.fpOrder = append(t.fpOrder, fpConst{label: label, val: val, cls: cls})
	return label
}

func (t *AMD64Target) reg(r ir.Ref, cls ir.Class, f *ir.Function) string {
	if r.Kind != ir.RReg {
		t.fail("amd64: expected a register destination, got %v", r.Kind)
		return "%rax"
	}
	return t.formatRef(r, cls, f)
}

// Reg32Name formats a reference as a 32/64-bit register or memory operand
// for the current instruction class.
func (t *AMD64Target) Reg32Name(r ir.Ref, cls ir.Class, f *ir.Function) string {
	if r.Kind == ir.RReg {
		if r.Val >= XMM0 {
			return t.formatRef(r, cls, f)
		}
		return "%" + t.Reg32(int(r.Val))
	}
	return t.formatRef(r, cls, f)
}

func (t *AMD64Target) formatRef(r ir.Ref, cls ir.Class, f *ir.Function) string {
	switch r.Kind {
	case ir.RReg:
		if r.Val >= XMM0 {
			return "%" + t.RegName(int(r.Val))
		}
		switch cls {
		case ir.Kb:
			return "%" + t.Reg8(int(r.Val))
		case ir.Kh:
			return "%" + t.Reg16(int(r.Val))
		case ir.Kw:
			return "%" + t.Reg32(int(r.Val))
		default:
			return "%" + t.RegName(int(r.Val))
		}
	case ir.RCon:
		return fmt.Sprintf("%d", f.Constants[r.Val].Val)
	case ir.RInt:
		return fmt.Sprintf("%d", int32(r.Val))
	case ir.RSym:
		idx := int(r.Val)
		if idx < len(t.currentGlobals) {
			return t.currentGlobals[idx]
		}
		return fmt.Sprintf("sym_%d", idx)
	case ir.RFrame:
		return fmt.Sprintf("-%d(%%rbp)", r.Val)
	case ir.RSlot:
		return fmt.Sprintf("-%d(%%rbp)", (r.Val+1)*8)
	case ir.RArg:
		return fmt.Sprintf("%d(%%rbp)", 16+r.Val)
	default:
		return fmt.Sprintf("ref_%d", r.Val)
	}
}

func (t *AMD64Target) addr(r ir.Ref, off int32, f *ir.Function) string {
	switch r.Kind {
	case ir.RReg:
		if int(off) == 0 {
			return "(" + t.formatRef(r, ir.Kl, nil) + ")"
		}
		return fmt.Sprintf("%d(%s)", off, t.formatRef(r, ir.Kl, nil))
	case ir.RCon, ir.RInt:
		val := int64(int32(r.Val))
		if r.Kind == ir.RCon {
			val = int64(f.Constants[r.Val].Val)
		}
		fmt.Fprintf(t.w(), "\tmovabsq $%d, %%rax\n", val)
		return fmt.Sprintf("%d(%%rax)", off)
	case ir.RFrame:
		return fmt.Sprintf("-%d(%%rbp)", int(r.Val)-int(off))
	case ir.RSlot:
		return fmt.Sprintf("-%d(%%rbp)", (int(r.Val)+1)*8-int(off))
	case ir.RArg:
		return fmt.Sprintf("%d(%%rbp)", 16+int(r.Val)+int(off))
	case ir.RSym:
		sym := t.formatRef(r, ir.Kl, nil)
		if t.symbolNeedsGOT(sym) {
			fmt.Fprintf(t.w(), "\tmovq %s@GOTPCREL(%%rip), %%rcx\n", sym)
			return fmt.Sprintf("%d(%%rcx)", off)
		}
		if off != 0 {
			return fmt.Sprintf("%s+%d(%%rip)", sym, off)
		}
		return fmt.Sprintf("%s(%%rip)", sym)
	default:
		t.fail("amd64: unsupported address %v", r.Kind)
		return "0(%rbp)"
	}
}

func (t *AMD64Target) immValue(r ir.Ref, f *ir.Function) int64 {
	if r.Kind == ir.RCon {
		return int64(f.Constants[r.Val].Val)
	}
	return int64(int32(r.Val))
}

func (t *AMD64Target) suffix(cls ir.Class) string {
	switch cls {
	case ir.Kw, ir.Kb, ir.Kh:
		return "l"
	case ir.Kl:
		return "q"
	case ir.Ks:
		return "ss"
	case ir.Kd:
		return "sd"
	default:
		return "q"
	}
}

func (t *AMD64Target) mov(cls ir.Class) string {
	switch cls {
	case ir.Kb:
		return "movb"
	case ir.Kh:
		return "movw"
	case ir.Kw:
		return "movl"
	case ir.Kl:
		return "movq"
	case ir.Ks:
		return "movss"
	case ir.Kd:
		return "movsd"
	default:
		return "movq"
	}
}
