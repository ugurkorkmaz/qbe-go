package arm64

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/ir"
)

// Integer scratch registers that the register allocator never assigns.
const (
	scratchGPR0 = 16
	scratchGPR1 = 17
	scratchGPR2 = 15
	scratchGPR3 = 14
)

// Floating-point scratch registers that the register allocator never assigns.
const (
	scratchFPR0 = 30
	scratchFPR1 = 31
)

func (t *ARM64Target) scratchGPR(cls ir.Class, reg int) string {
	if cls == ir.Kw || cls == ir.Kb || cls == ir.Kh {
		return fmt.Sprintf("w%d", reg)
	}
	return fmt.Sprintf("x%d", reg)
}

func (t *ARM64Target) scratchFPR(cls ir.Class, reg int) string {
	if cls == ir.Ks {
		return fmt.Sprintf("s%d", reg)
	}
	return fmt.Sprintf("d%d", reg)
}

// intOperand returns a register name for r, materializing constants into a
// scratch register when needed.
func (t *ARM64Target) intOperand(r ir.Ref, cls ir.Class, f *ir.Function, scratch int) string {
	if r.Kind == ir.RSym {
		addrReg := t.scratchGPR(ir.Kl, scratch)
		t.emitSymAddr(addrReg, t.formatRef(r, ir.Kl, f))
		return t.scratchGPR(cls, scratch)
	}
	if r.Kind == ir.RCon || r.Kind == ir.RInt {
		val := uint64(r.Val)
		if r.Kind == ir.RCon {
			val = f.Constants[r.Val].Val
		}
		dst := t.scratchGPR(cls, scratch)
		t.emitMoveImm(dst, val, cls == ir.Kl)
		return dst
	}
	return t.formatRef(r, cls, f)
}

// floatOperand returns a floating-point register name for r, materializing
// constants through a GPR scratch register and fmov when needed.
func (t *ARM64Target) floatOperand(r ir.Ref, cls ir.Class, f *ir.Function, scratch int) string {
	if r.Kind == ir.RCon || r.Kind == ir.RInt {
		val := uint64(r.Val)
		if r.Kind == ir.RCon {
			val = f.Constants[r.Val].Val
		}
		if cls == ir.Ks {
			t.emitMoveImm("w16", val, false)
			dst := t.scratchFPR(cls, scratch)
			fmt.Fprintf(t.w(), "\tfmov %s, w16\n", dst)
			return dst
		}
		t.emitMoveImm("x16", val, true)
		dst := t.scratchFPR(cls, scratch)
		fmt.Fprintf(t.w(), "\tfmov %s, x16\n", dst)
		return dst
	}
	return t.formatRef(r, cls, f)
}

func (t *ARM64Target) emitModulo(ins ir.Instruction, f *ir.Function) {
	dst := t.formatRef(ins.To, ins.Cls, f)
	src1 := t.intOperand(ins.Arg[0], ins.Cls, f, scratchGPR0)
	src2 := t.intOperand(ins.Arg[1], ins.Cls, f, scratchGPR1)

	divOp := "sdiv"
	if ins.Op == ir.Ourem {
		divOp = "udiv"
	}

	tmp := t.scratchGPR(ins.Cls, scratchGPR2)
	fmt.Fprintf(t.w(), "\t%s %s, %s, %s\n", divOp, tmp, src1, src2)
	fmt.Fprintf(t.w(), "\tmsub %s, %s, %s, %s\n", dst, tmp, src2, src1)
}

func (t *ARM64Target) emitMoveImm(dst string, val uint64, wide bool) {
	if val == 0 {
		zr := "xzr"
		if !wide {
			zr = "wzr"
		}
		fmt.Fprintf(t.w(), "\tmov %s, %s\n", dst, zr)
		return
	}

	first := val & 0xffff
	if !wide {
		first = val & 0xffff
	}
	fmt.Fprintf(t.w(), "\tmovz %s, #%d\n", dst, first)

	for shift := 16; shift < 64; shift += 16 {
		chunk := (val >> shift) & 0xffff
		if chunk != 0 {
			fmt.Fprintf(t.w(), "\tmovk %s, #%d, lsl #%d\n", dst, chunk, shift)
		}
		if !wide && shift == 16 {
			break
		}
	}
}

func (t *ARM64Target) emitBinop(name string, ins ir.Instruction, f *ir.Function) {
	dst := t.formatRef(ins.To, ins.Cls, f)

	if ins.Cls.IsFloat() {
		switch name {
		case "add":
			name = "fadd"
		case "sub":
			name = "fsub"
		case "mul":
			name = "fmul"
		case "sdiv", "udiv", "div":
			name = "fdiv"
		}
		src1 := t.floatOperand(ins.Arg[0], ins.Cls, f, scratchFPR0)
		src2 := t.floatOperand(ins.Arg[1], ins.Cls, f, scratchFPR1)
		fmt.Fprintf(t.w(), "\t%s %s, %s, %s\n", name, dst, src1, src2)
		return
	}

	src1 := t.intOperand(ins.Arg[0], ins.Cls, f, scratchGPR0)
	src2 := t.intOperand(ins.Arg[1], ins.Cls, f, scratchGPR1)
	fmt.Fprintf(t.w(), "\t%s %s, %s, %s\n", name, dst, src1, src2)
}

func (t *ARM64Target) emitCmp(cond string, ins ir.Instruction, f *ir.Function) {
	if ins.Cls.IsFloat() {
		src1 := t.floatOperand(ins.Arg[0], ins.Cls, f, scratchFPR0)
		src2 := t.floatOperand(ins.Arg[1], ins.Cls, f, scratchFPR1)
		fmt.Fprintf(t.w(), "\tfcmp %s, %s\n", src1, src2)
	} else {
		src1 := t.intOperand(ins.Arg[0], ins.Cls, f, scratchGPR0)
		src2 := t.intOperand(ins.Arg[1], ins.Cls, f, scratchGPR1)
		fmt.Fprintf(t.w(), "\tcmp %s, %s\n", src1, src2)
	}
	fmt.Fprintf(t.w(), "\tcset %s, %s\n", t.formatRef(ins.To, ir.Kw, f), cond)
}
