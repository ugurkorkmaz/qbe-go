package amd64

import (
	"fmt"
	"strings"

	"github.com/ugurkorkmaz/qbe-go/ir"
)

func (t *AMD64Target) emitIns(ins ir.Instruction, f *ir.Function) {
	switch ins.Op {
	case ir.Onop:
		return
	case ir.Ocopy:
		t.emitCopy(ins, f)
	case ir.Oadd, ir.Osub, ir.Omul, ir.Oand, ir.Oor, ir.Oxor:
		t.emitBinop(ins, f)
	case ir.Oneg:
		dst := t.reg(ins.To, ins.Cls, f)
		fmt.Fprintf(t.w(), "\tneg%s %s\n", t.suffix(ins.Cls), dst)
	case ir.Odiv, ir.Oudiv, ir.Orem, ir.Ourem:
		t.emitDiv(ins, f)
	case ir.Osar, ir.Oshr, ir.Oshl:
		t.emitShift(ins, f)
	case ir.Oload, ir.Oloadsb, ir.Oloadub, ir.Oloadsh, ir.Oloaduh,
		ir.Oloadsw, ir.Oloaduw:
		t.emitLoad(ins, f)
	case ir.Ostoreb, ir.Ostoreh, ir.Ostorew, ir.Ostorel, ir.Ostores, ir.Ostored:
		t.emitStore(ins, f)
	case ir.Oextsb, ir.Oextub, ir.Oextsh, ir.Oextuh, ir.Oextsw, ir.Oextuw:
		t.emitExt(ins, f)
	case ir.Ocall:
		target := t.formatRef(ins.Arg[0], ir.Kl, f)
		if ins.Arg[0].Kind == ir.RReg {
			fmt.Fprintf(t.w(), "\tcall *%s\n", target)
		} else {
			fmt.Fprintf(t.w(), "\tcall %s\n", target)
		}
	case ir.Oceqw, ir.Ocnew, ir.Ocsltw, ir.Ocslew, ir.Ocsgtw, ir.Ocsgew,
		ir.Ocultw, ir.Oculew, ir.Ocugtw, ir.Ocugew:
		t.emitIntCmp(ins, f)
	case ir.Oceql, ir.Ocnel, ir.Ocsltl, ir.Ocslel, ir.Ocsgtl, ir.Ocsgel,
		ir.Ocultl, ir.Oculel, ir.Ocugtl, ir.Ocugel:
		t.emitIntCmp(ins, f)
	case ir.Oceqs, ir.Ocnes, ir.Oclts, ir.Ocles, ir.Ocgts, ir.Ocges,
		ir.Ocos, ir.Ocuos,
		ir.Oceqd, ir.Ocned, ir.Ocltd, ir.Ocled, ir.Ocgtd, ir.Ocged,
		ir.Ocod, ir.Ocuod:
		t.emitFloatCmp(ins, f)
	case ir.Oalloc4, ir.Oalloc8, ir.Oalloc16:
		t.fail("amd64: dynamic alloc is not supported yet")
	case ir.Opar, ir.Oparc, ir.Opare, ir.Oarg, ir.Oargc, ir.Oarge, ir.Oargv,
		ir.Ovastart, ir.Ovaarg, ir.Oblit, ir.Omadd, ir.Omsub, ir.Otlsaddr:
		t.fail("amd64: unsupported instruction %s", ins.Op)
	default:
		t.fail("amd64: unsupported instruction %s", ins.Op)
	}
}

func (t *AMD64Target) emitCopy(ins ir.Instruction, f *ir.Function) {
	dst := t.reg(ins.To, ins.Cls, f)
	src := ins.Arg[0]
	switch src.Kind {
	case ir.RReg:
		fmt.Fprintf(t.w(), "\t%s %s, %s\n", t.mov(ins.Cls), t.formatRef(src, ins.Cls, f), dst)
	case ir.RInt:
		fmt.Fprintf(t.w(), "\tmov%s $%d, %s\n", t.suffix(ins.Cls), int32(src.Val), dst)
	case ir.RCon:
		val := f.Constants[src.Val].Val
		if ins.Cls == ir.Ks {
			fmt.Fprintf(t.w(), "\tmovl $%d, %%eax\n", uint32(val))
			fmt.Fprintf(t.w(), "\tmovd %%eax, %s\n", dst)
			return
		}
		if ins.Cls == ir.Kd {
			fmt.Fprintf(t.w(), "\tmovabsq $%d, %%rax\n", val)
			fmt.Fprintf(t.w(), "\tmovq %%rax, %s\n", dst)
			return
		}
		if ins.Cls == ir.Kl {
			fmt.Fprintf(t.w(), "\tmovabsq $%d, %s\n", val, dst)
		} else {
			fmt.Fprintf(t.w(), "\tmovl $%d, %s\n", int32(val), dst)
		}
	case ir.RSym:
		fmt.Fprintf(t.w(), "\tleaq %s(%%rip), %s\n", t.formatRef(src, ir.Kl, f), dst)
	case ir.RFrame, ir.RSlot, ir.RArg:
		fmt.Fprintf(t.w(), "\tleaq %s, %s\n", t.addr(src, 0), dst)
	default:
		t.fail("amd64: unsupported copy source %v", src.Kind)
	}
}

func (t *AMD64Target) emitBinop(ins ir.Instruction, f *ir.Function) {
	op := map[ir.Opcode]string{
		ir.Oadd: "add", ir.Osub: "sub", ir.Omul: "imul",
		ir.Oand: "and", ir.Oor: "or", ir.Oxor: "xor",
	}[ins.Op]
	if ins.Cls.IsFloat() {
		op = map[ir.Opcode]string{ir.Oadd: "add", ir.Osub: "sub", ir.Omul: "mul"}[ins.Op]
		if op == "" {
			t.fail("amd64: unsupported float operation %s", ins.Op)
			return
		}
		sfx := "sd"
		if ins.Cls == ir.Ks {
			sfx = "ss"
		}
		dst := t.reg(ins.To, ins.Cls, f)
		a := t.floatOperand(ins.Arg[0], ins.Cls, f, scratchFPR)
		b := t.floatOperand(ins.Arg[1], ins.Cls, f, scratchFPR2)
		if dst == b {
			if ins.Op == ir.Oadd || ins.Op == ir.Omul {
				fmt.Fprintf(t.w(), "\t%s%s %s, %s\n", op, sfx, a, dst)
				return
			}
			fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", sfx, b, scratchFPR2)
			fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", sfx, a, dst)
			fmt.Fprintf(t.w(), "\t%s%s %s, %s\n", op, sfx, scratchFPR2, dst)
			return
		}
		if dst != a {
			fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", sfx, a, dst)
		}
		fmt.Fprintf(t.w(), "\t%s%s %s, %s\n", op, sfx, b, dst)
		return
	}
	dst := t.reg(ins.To, ins.Cls, f)
	sa := t.operandScratch(ins.Cls, false)
	sb := t.operandScratch(ins.Cls, true)
	a := t.intOperand(ins.Arg[0], ins.Cls, f, sa)
	b := t.intOperand(ins.Arg[1], ins.Cls, f, sb)
	if ins.Op == ir.Omul && strings.HasPrefix(b, "$") {
		if dst != a {
			fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", t.suffix(ins.Cls), a, dst)
		}
		fmt.Fprintf(t.w(), "\timul%s %s, %s, %s\n", t.suffix(ins.Cls), b, dst, dst)
		return
	}
	commutative := ins.Op == ir.Oadd || ins.Op == ir.Omul || ins.Op == ir.Oand || ins.Op == ir.Oor || ins.Op == ir.Oxor
	if dst == a {
		fmt.Fprintf(t.w(), "\t%s%s %s, %s\n", op, t.suffix(ins.Cls), b, dst)
		return
	}
	if commutative && dst == b {
		fmt.Fprintf(t.w(), "\t%s%s %s, %s\n", op, t.suffix(ins.Cls), a, dst)
		return
	}
	if dst == b {
		// b is a real register here (materialized operands use scratch
		// registers), so the second scratch is free as a temporary.
		fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", t.suffix(ins.Cls), b, sb)
		fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", t.suffix(ins.Cls), a, dst)
		fmt.Fprintf(t.w(), "\t%s%s %s, %s\n", op, t.suffix(ins.Cls), sb, dst)
		return
	}
	fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", t.suffix(ins.Cls), a, dst)
	fmt.Fprintf(t.w(), "\t%s%s %s, %s\n", op, t.suffix(ins.Cls), b, dst)
}

func (t *AMD64Target) emitDiv(ins ir.Instruction, f *ir.Function) {
	if ins.Cls != ir.Kw && ins.Cls != ir.Kl {
		t.fail("amd64: division is only implemented for integers")
		return
	}
	sfx := t.suffix(ins.Cls)
	ax, dx := "%rax", "%rdx"
	if ins.Cls == ir.Kw {
		ax, dx = "%eax", "%edx"
	}
	scratch := t.operandScratch(ins.Cls, false)
	src1 := t.intOperand(ins.Arg[0], ins.Cls, f, scratch)
	src2 := t.intOperand(ins.Arg[1], ins.Cls, f, scratch)
	fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", sfx, src1, ax)
	fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", sfx, src2, scratch)
	if ins.Op == ir.Odiv || ins.Op == ir.Orem {
		fmt.Fprintf(t.w(), "\t%s\n", map[ir.Class]string{ir.Kw: "cltd", ir.Kl: "cqto"}[ins.Cls])
		fmt.Fprintf(t.w(), "\tidiv%s %s\n", map[ir.Class]string{ir.Kw: "l", ir.Kl: "q"}[ins.Cls], scratch)
	} else {
		fmt.Fprintf(t.w(), "\txor %s, %s\n", dx, dx)
		fmt.Fprintf(t.w(), "\tdiv%s %s\n", map[ir.Class]string{ir.Kw: "l", ir.Kl: "q"}[ins.Cls], scratch)
	}
	result := ax
	if ins.Op == ir.Orem || ins.Op == ir.Ourem {
		result = dx
	}
	dst := t.reg(ins.To, ins.Cls, f)
	fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", sfx, result, dst)
}

func (t *AMD64Target) emitShift(ins ir.Instruction, f *ir.Function) {
	op := map[ir.Opcode]string{ir.Osar: "sar", ir.Oshr: "shr", ir.Oshl: "shl"}[ins.Op]
	dst := t.reg(ins.To, ins.Cls, f)
	src := t.intOperand(ins.Arg[0], ins.Cls, f, t.operandScratch(ins.Cls, false))
	fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", t.suffix(ins.Cls), src, dst)
	if ins.Arg[1].Kind == ir.RInt || ins.Arg[1].Kind == ir.RCon {
		imm := t.immValue(ins.Arg[1], f)
		fmt.Fprintf(t.w(), "\t%s%s $%d, %s\n", op, t.suffix(ins.Cls), imm, dst)
		return
	}
	shift := t.intOperand(ins.Arg[1], ir.Kw, f, t.operandScratch(ir.Kw, false))
	if shift != "%ecx" {
		fmt.Fprintf(t.w(), "\tmovl %s, %%ecx\n", shift)
	}
	fmt.Fprintf(t.w(), "\t%s%s %%cl, %s\n", op, t.suffix(ins.Cls), dst)
}

func (t *AMD64Target) emitIntCmp(ins ir.Instruction, f *ir.Function) {
	cond := map[ir.Opcode]string{
		ir.Oceqw: "e", ir.Ocnew: "ne",
		ir.Ocsltw: "l", ir.Ocslew: "le", ir.Ocsgtw: "g", ir.Ocsgew: "ge",
		ir.Ocultw: "b", ir.Oculew: "be", ir.Ocugtw: "a", ir.Ocugew: "ae",
		ir.Oceql: "e", ir.Ocnel: "ne",
		ir.Ocsltl: "l", ir.Ocslel: "le", ir.Ocsgtl: "g", ir.Ocsgel: "ge",
		ir.Ocultl: "b", ir.Oculel: "be", ir.Ocugtl: "a", ir.Ocugel: "ae",
	}[ins.Op]
	if cond == "" {
		t.fail("amd64: unsupported comparison %s", ins.Op)
		return
	}
	sa := t.operandScratch(ins.Cls, false)
	src1 := t.intOperand(ins.Arg[0], ins.Cls, f, sa)
	src2 := t.intOperand(ins.Arg[1], ins.Cls, f, t.operandScratch(ins.Cls, true))
	if strings.HasPrefix(src1, "$") {
		if strings.HasPrefix(src2, "$") {
			// Both sides are immediates; materialize the left one.
			fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", t.suffix(ins.Cls), src1, sa)
			src1 = sa
		} else {
			// x86 requires an immediate in the source position; swapping
			// the operands also flips the condition.
			src1, src2 = src2, src1
			cond = swapCondition(cond)
		}
	}
	fmt.Fprintf(t.w(), "\tcmp%s %s, %s\n", t.suffix(ins.Cls), src2, src1)
	dst := t.Reg32Name(ins.To, ir.Kw, f)
	dst8 := "%al"
	if ins.To.Kind == ir.RReg {
		dst8 = "%" + t.Reg8(int(ins.To.Val))
	}
	fmt.Fprintf(t.w(), "\tset%s %s\n", cond, dst8)
	fmt.Fprintf(t.w(), "\tmovzbl %s, %s\n", dst8, dst)
}

func swapCondition(cond string) string {
	switch cond {
	case "l":
		return "g"
	case "g":
		return "l"
	case "le":
		return "ge"
	case "ge":
		return "le"
	case "b":
		return "a"
	case "a":
		return "b"
	case "be":
		return "ae"
	case "ae":
		return "be"
	default:
		return cond
	}
}

func (t *AMD64Target) emitFloatCmp(ins ir.Instruction, f *ir.Function) {
	cond := map[ir.Opcode]string{
		ir.Oceqs: "e", ir.Ocnes: "ne", ir.Oclts: "b", ir.Ocles: "be",
		ir.Ocgts: "a", ir.Ocges: "ae", ir.Ocos: "np", ir.Ocuos: "p",
		ir.Oceqd: "e", ir.Ocned: "ne", ir.Ocltd: "b", ir.Ocled: "be",
		ir.Ocgtd: "a", ir.Ocged: "ae", ir.Ocod: "np", ir.Ocuod: "p",
	}[ins.Op]
	if cond == "" {
		t.fail("amd64: unsupported float comparison %s", ins.Op)
		return
	}
	sfx := "ss"
	if ins.Op == ir.Oceqd || ins.Op == ir.Ocned || ins.Op == ir.Ocltd ||
		ins.Op == ir.Ocled || ins.Op == ir.Ocgtd || ins.Op == ir.Ocged ||
		ins.Op == ir.Ocod || ins.Op == ir.Ocuod {
		sfx = "sd"
	}
	cls := ir.Ks
	if sfx == "sd" {
		cls = ir.Kd
	}
	a := t.floatOperand(ins.Arg[0], cls, f, scratchFPR)
	b := t.floatOperand(ins.Arg[1], cls, f, scratchFPR2)
	fmt.Fprintf(t.w(), "\tucomi%s %s, %s\n", sfx, b, a)
	dst := t.Reg32Name(ins.To, ir.Kw, f)
	dst8 := "%al"
	if ins.To.Kind == ir.RReg {
		dst8 = "%" + t.Reg8(int(ins.To.Val))
	}
	// ucomi* reports unordered as ZF=PF=CF=1. The ordered predicates must
	// mask out the parity flag; != is true when unordered.
	switch ins.Op {
	case ir.Oceqs, ir.Oceqd:
		fmt.Fprintf(t.w(), "\tsete %s\n", dst8)
		fmt.Fprintf(t.w(), "\tsetnp %%cl\n")
		fmt.Fprintf(t.w(), "\tandb %%cl, %s\n", dst8)
	case ir.Ocnes, ir.Ocned:
		fmt.Fprintf(t.w(), "\tsetne %s\n", dst8)
		fmt.Fprintf(t.w(), "\tsetp %%cl\n")
		fmt.Fprintf(t.w(), "\torb %%cl, %s\n", dst8)
	case ir.Oclts, ir.Ocltd:
		fmt.Fprintf(t.w(), "\tsetb %s\n", dst8)
		fmt.Fprintf(t.w(), "\tsetnp %%cl\n")
		fmt.Fprintf(t.w(), "\tandb %%cl, %s\n", dst8)
	case ir.Ocles, ir.Ocled:
		fmt.Fprintf(t.w(), "\tsetbe %s\n", dst8)
		fmt.Fprintf(t.w(), "\tsetnp %%cl\n")
		fmt.Fprintf(t.w(), "\tandb %%cl, %s\n", dst8)
	default:
		fmt.Fprintf(t.w(), "\tset%s %s\n", cond, dst8)
	}
	fmt.Fprintf(t.w(), "\tmovzbl %s, %s\n", dst8, dst)
}

func (t *AMD64Target) emitExt(ins ir.Instruction, f *ir.Function) {
	dst := t.reg(ins.To, ins.Cls, f)
	srcCls := ir.Kw
	switch ins.Op {
	case ir.Oextsb, ir.Oextub:
		srcCls = ir.Kb
	case ir.Oextsh, ir.Oextuh:
		srcCls = ir.Kh
	}
	src := t.formatRef(ins.Arg[0], srcCls, f)
	wide := ins.Cls == ir.Kl
	switch ins.Op {
	case ir.Oextsb:
		if wide {
			fmt.Fprintf(t.w(), "\tmovsbq %s, %s\n", src, dst)
		} else {
			fmt.Fprintf(t.w(), "\tmovsbl %s, %s\n", src, dst)
		}
	case ir.Oextub:
		if wide {
			fmt.Fprintf(t.w(), "\tmovzbq %s, %s\n", src, dst)
		} else {
			fmt.Fprintf(t.w(), "\tmovzbl %s, %s\n", src, dst)
		}
	case ir.Oextsh:
		if wide {
			fmt.Fprintf(t.w(), "\tmovswq %s, %s\n", src, dst)
		} else {
			fmt.Fprintf(t.w(), "\tmovswl %s, %s\n", src, dst)
		}
	case ir.Oextuh:
		if wide {
			fmt.Fprintf(t.w(), "\tmovzwq %s, %s\n", src, dst)
		} else {
			fmt.Fprintf(t.w(), "\tmovzwl %s, %s\n", src, dst)
		}
	case ir.Oextsw:
		if wide {
			fmt.Fprintf(t.w(), "\tmovslq %s, %s\n", src, dst)
		} else {
			fmt.Fprintf(t.w(), "\tmovl %s, %s\n", src, dst)
		}
	case ir.Oextuw:
		fmt.Fprintf(t.w(), "\tmovl %s, %s\n", src, dst)
	}
}

func (t *AMD64Target) emitLoad(ins ir.Instruction, f *ir.Function) {
	dst := t.reg(ins.To, ins.Cls, f)
	addr := t.addr(ins.Arg[0], ins.Off)
	mnemonic := t.mov(ins.Cls)
	wide := ins.Cls == ir.Kl
	switch ins.Op {
	case ir.Oloadsb:
		if wide {
			mnemonic = "movsbq"
		} else {
			mnemonic = "movsbl"
		}
	case ir.Oloadub:
		if wide {
			mnemonic = "movzbq"
		} else {
			mnemonic = "movzbl"
		}
	case ir.Oloadsh:
		if wide {
			mnemonic = "movswq"
		} else {
			mnemonic = "movswl"
		}
	case ir.Oloaduh:
		if wide {
			mnemonic = "movzwq"
		} else {
			mnemonic = "movzwl"
		}
	case ir.Oloadsw:
		if wide {
			mnemonic = "movslq"
		} else {
			mnemonic = "movl"
		}
	case ir.Oloaduw:
		mnemonic = "movl"
	}
	fmt.Fprintf(t.w(), "\t%s %s, %s\n", mnemonic, addr, dst)
}

func (t *AMD64Target) emitStore(ins ir.Instruction, f *ir.Function) {
	addr := t.addr(ins.Arg[1], ins.Off)
	cls := ins.Cls
	switch ins.Op {
	case ir.Ostoreb:
		cls = ir.Kb
	case ir.Ostoreh:
		cls = ir.Kh
	case ir.Ostorew:
		cls = ir.Kw
	case ir.Ostorel:
		cls = ir.Kl
	case ir.Ostores:
		cls = ir.Ks
	case ir.Ostored:
		cls = ir.Kd
	}
	var src string
	if cls.IsFloat() {
		src = t.floatOperand(ins.Arg[0], cls, f, scratchFPR)
	} else {
		src = t.intOperand(ins.Arg[0], cls, f, t.operandScratch(cls, false))
	}
	if ins.Op == ir.Ostorel && (ins.Arg[0].Kind == ir.RCon || ins.Arg[0].Kind == ir.RInt) {
		val := t.immValue(ins.Arg[0], f)
		if val < -2147483648 || val > 2147483647 {
			fmt.Fprintf(t.w(), "\tmovabsq $%d, %%r11\n", val)
			src = "%r11"
		}
	}
	mnemonic := map[ir.Opcode]string{
		ir.Ostoreb: "movb", ir.Ostoreh: "movw", ir.Ostorew: "movl",
		ir.Ostorel: "movq", ir.Ostores: "movss", ir.Ostored: "movsd",
	}[ins.Op]
	if mnemonic == "" {
		mnemonic = t.mov(ins.Cls)
	}
	fmt.Fprintf(t.w(), "\t%s %s, %s\n", mnemonic, src, addr)
}
