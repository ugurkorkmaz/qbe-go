package arm64

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/ir"
)

// Scratch registers are reserved by the register allocator. Instructions may
// use them for constants, temporary addresses, blit counters, and other
// short-lived values without worrying about clobbering user values.
const (
	scratchGPR0 = 16
	scratchGPR1 = 17
	scratchGPR2 = 15
	scratchGPR3 = 14
)

// FPR scratch registers are excluded from the allocator's float list.
const (
	scratchFPR0 = 30
	scratchFPR1 = 31
)

// scratchGPR formats a scratch GPR using w-register names for 32-bit classes
// and x-register names for 64-bit classes.
func (t *ARM64Target) scratchGPR(cls ir.Class, reg int) string {
	if cls == ir.Kw || cls == ir.Kb || cls == ir.Kh {
		return fmt.Sprintf("w%d", reg)
	}
	return fmt.Sprintf("x%d", reg)
}

// scratchFPR formats a scratch FPR using sN for single precision and dN for
// double precision.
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

// emitModulo lowers integer remainder without a hardware remainder opcode:
//
//	tmp = a / b
//	dst = a - tmp*b      // msub
//
// udiv is used for Ourem; sdiv for Orem.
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

// emitMoveImm loads an immediate using movz/movk.
// ARM64 cannot encode arbitrary 32/64-bit immediates in one instruction, so
// the value is built from 16-bit chunks. A zero value uses the zero register.
func (t *ARM64Target) emitMoveImm(dst string, val uint64, wide bool) {
	if val == 0 {
		zr := "xzr"
		if !wide {
			zr = "wzr"
		}
		fmt.Fprintf(t.w(), "\tmov %s, %s\n", dst, zr)
		return
	}

	mask := ^uint64(0)
	maxShift := 48
	if !wide {
		mask = 0xffffffff
		maxShift = 16
	}
	val &= mask

	// Pick movz or movn depending on which needs fewer 16-bit chunks. movz
	// starts with zeros above the low chunk, while movn starts with ones.
	// In particular, small negative constants such as -1 and -8 become one
	// movn instruction instead of a movz plus several movk instructions.
	movzCount := 1
	movnCount := 1
	for shift := 16; shift <= maxShift; shift += 16 {
		chunk := (val >> uint(shift)) & 0xffff
		if chunk != 0 {
			movzCount++
		}
		if chunk != 0xffff {
			movnCount++
		}
	}

	if movnCount < movzCount {
		fmt.Fprintf(t.w(), "\tmovn %s, #%d\n", dst, (^val)&0xffff)
		for shift := 16; shift <= maxShift; shift += 16 {
			chunk := (val >> uint(shift)) & 0xffff
			if chunk != 0xffff {
				fmt.Fprintf(t.w(), "\tmovk %s, #%d, lsl #%d\n", dst, chunk, shift)
			}
		}
		return
	}

	fmt.Fprintf(t.w(), "\tmovz %s, #%d\n", dst, val&0xffff)
	for shift := 16; shift <= maxShift; shift += 16 {
		chunk := (val >> uint(shift)) & 0xffff
		if chunk != 0 {
			fmt.Fprintf(t.w(), "\tmovk %s, #%d, lsl #%d\n", dst, chunk, shift)
		}
	}
}

// emitBinop emits an integer or floating binary operation. Integer constants
// are materialized into scratch registers first. Float mnemonics are selected
// automatically from the generic names add/sub/mul/div.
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

	// Fold small add/sub immediates into the instruction instead of
	// materializing them in a scratch register.
	if name == "add" || name == "sub" {
		if imm, ok := intConst(ins.Arg[1], ins.Cls, f); ok {
			if op, amount, ok := addSubImmediate(name, imm); ok {
				src := t.intOperand(ins.Arg[0], ins.Cls, f, scratchGPR0)
				fmt.Fprintf(t.w(), "\t%s %s, %s, #%d\n", op, dst, src, amount)
				return
			}
		}
		if name == "add" {
			if imm, ok := intConst(ins.Arg[0], ins.Cls, f); ok {
				if op, amount, ok := addSubImmediate(name, imm); ok {
					src := t.intOperand(ins.Arg[1], ins.Cls, f, scratchGPR0)
					fmt.Fprintf(t.w(), "\t%s %s, %s, #%d\n", op, dst, src, amount)
					return
				}
			}
		}
	}

	src1 := t.intOperand(ins.Arg[0], ins.Cls, f, scratchGPR0)
	src2 := t.intOperand(ins.Arg[1], ins.Cls, f, scratchGPR1)
	fmt.Fprintf(t.w(), "\t%s %s, %s, %s\n", name, dst, src1, src2)
}

// intConst returns the signed value of an integer constant reference.
func intConst(r ir.Ref, cls ir.Class, f *ir.Function) (int64, bool) {
	switch r.Kind {
	case ir.RInt:
		return int64(int32(r.Val)), true
	case ir.RCon:
		if int(r.Val) >= len(f.Constants) {
			return 0, false
		}
		v := f.Constants[r.Val].Val
		if cls.IsWide() {
			return int64(v), true
		}
		return int64(int32(v)), true
	}
	return 0, false
}

// addSubImmediate rewrites an add/sub with a small immediate into a single
// ARM64 immediate instruction. Negative immediates flip the operation.
func addSubImmediate(op string, imm int64) (string, uint64, bool) {
	if imm >= 0 && imm <= 4095 {
		return op, uint64(imm), true
	}
	if imm < 0 && -imm <= 4095 {
		if op == "add" {
			return "sub", uint64(-imm), true
		}
		return "add", uint64(-imm), true
	}
	return "", 0, false
}

// emitCmp emits a comparison followed by cset. The branch-fusion path uses
// emitCmpOnly instead and keeps the flags live until the branch.
func (t *ARM64Target) emitCmp(cond string, ins ir.Instruction, f *ir.Function) {
	if ins.Cls.IsFloat() {
		src1 := t.floatOperand(ins.Arg[0], ins.Cls, f, scratchFPR0)
		src2 := t.floatOperand(ins.Arg[1], ins.Cls, f, scratchFPR1)
		fmt.Fprintf(t.w(), "\tfcmp %s, %s\n", src1, src2)
	} else {
		src1, src2 := t.cmpOperands(ins, f)
		fmt.Fprintf(t.w(), "\tcmp %s, %s\n", src1, src2)
	}
	fmt.Fprintf(t.w(), "\tcset %s, %s\n", t.formatRef(ins.To, ir.Kw, f), swappedCmpCond(cond, ins))
}

// cmpOperands formats the two integer compare operands. ARM64 only permits
// an immediate in the second position, so a constant on the left is swapped
// with its inverse condition applied by the caller.
func (t *ARM64Target) cmpOperands(ins ir.Instruction, f *ir.Function) (string, string) {
	left, right := ins.Arg[0], ins.Arg[1]
	if isConstRef(left) && !isConstRef(right) {
		return t.intOperand(right, ins.Cls, f, scratchGPR0), t.cmpOperand(left, ins.Cls, f, scratchGPR1)
	}
	return t.intOperand(left, ins.Cls, f, scratchGPR0), t.cmpOperand(right, ins.Cls, f, scratchGPR1)
}

// cmpOperand keeps small integer constants as cmp immediates instead of
// materializing them into a scratch register first.
func (t *ARM64Target) cmpOperand(r ir.Ref, cls ir.Class, f *ir.Function, scratch int) string {
	if r.Kind == ir.RCon || r.Kind == ir.RInt {
		val := uint64(r.Val)
		if r.Kind == ir.RCon {
			val = f.Constants[r.Val].Val
		}
		if val <= 4095 {
			return fmt.Sprintf("#%d", val)
		}
	}
	return t.intOperand(r, cls, f, scratch)
}

func swappedCmpCond(cond string, ins ir.Instruction) string {
	if ins.Cls.IsFloat() || !isConstRef(ins.Arg[0]) || isConstRef(ins.Arg[1]) {
		return cond
	}
	switch cond {
	case "lt":
		return "gt"
	case "gt":
		return "lt"
	case "le":
		return "ge"
	case "ge":
		return "le"
	case "lo":
		return "hi"
	case "hi":
		return "lo"
	case "ls":
		return "hs"
	case "hs":
		return "ls"
	default:
		return cond
	}
}
