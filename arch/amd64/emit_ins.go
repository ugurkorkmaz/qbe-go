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
		if ins.Cls.IsFloat() {
			t.emitFloatNeg(ins, f)
			return
		}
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
	case ir.Oexts, ir.Otruncd:
		t.emitFloatConv(ins, f)
	case ir.Ocast:
		t.emitCast(ins, f)
	case ir.Ostosi, ir.Ostoui, ir.Odtosi, ir.Odtoui:
		t.emitFpToInt(ins, f)
	case ir.Oswtof, ir.Ouwtof, ir.Osltof, ir.Oultof:
		t.emitIntToFp(ins, f)
	case ir.Oaddr:
		t.emitAddr(ins, f)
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
	case ir.Ovaarg:
		t.emitVaarg(ins, f)
	case ir.Oblit:
		t.emitBlit(ins, f)
	case ir.Oblitn:
		t.emitBlitForward(ins, f)
	case ir.Otlsaddr:
		t.emitTlsAddr(ins, f)
	case ir.Oalloc4, ir.Oalloc8, ir.Oalloc16:
		t.emitAlloc(ins, f)
	case ir.Opar, ir.Oparc, ir.Opare, ir.Oarg, ir.Oargc, ir.Oarge, ir.Oargv,
		ir.Ovastart, ir.Omadd, ir.Omsub:
		t.fail("amd64: unsupported instruction %s", ins.Op)
	default:
		t.fail("amd64: unsupported instruction %s", ins.Op)
	}
}

func (t *AMD64Target) emitAddr(ins ir.Instruction, f *ir.Function) {
	scale := int(t.immValue(ins.Arg[2], f))
	if scale != 1 && scale != 2 && scale != 4 && scale != 8 {
		t.fail("amd64: invalid folded address scale %d", scale)
		return
	}
	dst := t.reg(ins.To, ir.Kl, f)
	baseRef, indexRef := ins.Arg[0], ins.Arg[1]
	baseVal, baseImm := addressImm(baseRef, f)
	indexVal, indexImm := addressImm(indexRef, f)

	switch {
	case baseImm && indexImm:
		val := baseVal + indexVal*int64(scale) + int64(ins.Off)
		t.emitInt64Const(ins.To, uint64(val), f)
		return
	case indexImm && !baseImm && baseRef.Kind == ir.RReg:
		disp := indexVal*int64(scale) + int64(ins.Off)
		fmt.Fprintf(t.w(), "\tleaq %d(%s), %s\n", disp, t.formatRef(baseRef, ir.Kl, f), dst)
		return
	case baseImm && !indexImm && indexRef.Kind == ir.RReg:
		disp := baseVal + int64(ins.Off)
		fmt.Fprintf(t.w(), "\tleaq %d(,%s,%d), %s\n", disp, t.formatRef(indexRef, ir.Kl, f), scale, dst)
		return
	}

	base := t.formatRef(baseRef, ir.Kl, f)
	index := t.formatRef(indexRef, ir.Kl, f)
	if !strings.HasPrefix(base, "%") || !strings.HasPrefix(index, "%") {
		t.fail("amd64: invalid folded address")
		return
	}
	if ins.Off != 0 {
		fmt.Fprintf(t.w(), "\tleaq %d(%s,%s,%d), %s\n", ins.Off, base, index, scale, dst)
		return
	}
	fmt.Fprintf(t.w(), "\tleaq (%s,%s,%d), %s\n", base, index, scale, dst)
}

// addressImm returns the integer value of a constant address operand.
func addressImm(r ir.Ref, f *ir.Function) (int64, bool) {
	switch r.Kind {
	case ir.RInt:
		return int64(int32(r.Val)), true
	case ir.RCon:
		return int64(f.Constants[r.Val].Val), true
	}
	return 0, false
}

func (t *AMD64Target) emitCopy(ins ir.Instruction, f *ir.Function) {
	dst := t.reg(ins.To, ins.Cls, f)
	src := ins.Arg[0]
	switch src.Kind {
	case ir.RReg:
		fmt.Fprintf(t.w(), "\t%s %s, %s\n", t.mov(ins.Cls), t.formatRef(src, ins.Cls, f), dst)
	case ir.RInt:
		if src.Val == 0 && (ins.Cls == ir.Kw || ins.Cls == ir.Kl) {
			reg := t.Reg32Name(ins.To, ir.Kw, f)
			fmt.Fprintf(t.w(), "\txorl %s, %s\n", reg, reg)
			return
		}
		fmt.Fprintf(t.w(), "\tmov%s $%d, %s\n", t.suffix(ins.Cls), int32(src.Val), dst)
	case ir.RCon:
		val := f.Constants[src.Val].Val
		if ins.Cls.IsFloat() {
			t.loadFloatConst(val, ins.Cls, dst, f)
			return
		}
		if val == 0 && (ins.Cls == ir.Kw || ins.Cls == ir.Kl) {
			reg := t.Reg32Name(ins.To, ir.Kw, f)
			fmt.Fprintf(t.w(), "\txorl %s, %s\n", reg, reg)
			return
		}
		if ins.Cls == ir.Kl {
			t.emitInt64Const(ins.To, val, f)
		} else {
			fmt.Fprintf(t.w(), "\tmovl $%d, %s\n", int32(val), dst)
		}
	case ir.RSym:
		t.emitSymAddr(dst, t.formatRef(src, ir.Kl, f))
	case ir.RFrame, ir.RSlot, ir.RArg:
		fmt.Fprintf(t.w(), "\tleaq %s, %s\n", t.addr(src, 0, f), dst)
	case ir.RUndef:
		// Copying undef defines no value; phi elimination can emit such
		// copies for edges that never observe the result.
	default:
		t.fail("amd64: unsupported copy source %v", src.Kind)
	}
}

// emitInt64Const uses the shortest x86-64 form for a constant. Sign-extended
// imm32 values use movq; positive imm32 values can use a zero-extending movl.
func (t *AMD64Target) emitInt64Const(to ir.Ref, val uint64, f *ir.Function) {
	signed := int64(val)
	if signed >= -2147483648 && signed <= 2147483647 {
		fmt.Fprintf(t.w(), "\tmovq $%d, %s\n", signed, t.reg(to, ir.Kl, f))
		return
	}
	if val <= 0xffffffff {
		fmt.Fprintf(t.w(), "\tmovl $%d, %s\n", uint32(val), t.Reg32Name(to, ir.Kw, f))
		return
	}
	fmt.Fprintf(t.w(), "\tmovabsq $%d, %s\n", val, t.reg(to, ir.Kl, f))
}

func (t *AMD64Target) emitBinop(ins ir.Instruction, f *ir.Function) {
	op := map[ir.Opcode]string{
		ir.Oadd: "add", ir.Osub: "sub", ir.Omul: "imul",
		ir.Oand: "and", ir.Oor: "or", ir.Oxor: "xor",
	}[ins.Op]
	if ins.Cls.IsFloat() {
		op = map[ir.Opcode]string{ir.Oadd: "add", ir.Osub: "sub", ir.Omul: "mul", ir.Odiv: "div"}[ins.Op]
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
	if ins.Cls.IsFloat() {
		if ins.Op == ir.Odiv {
			t.emitBinop(ins, f)
			return
		}
		t.fail("amd64: unsupported float division %s", ins.Op)
		return
	}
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
	ts := t.suffix(ins.Cls)
	if ins.Arg[1].Kind == ir.RInt || ins.Arg[1].Kind == ir.RCon {
		src := t.intOperand(ins.Arg[0], ins.Cls, f, t.operandScratch(ins.Cls, false))
		fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", ts, src, dst)
		imm := t.immValue(ins.Arg[1], f)
		fmt.Fprintf(t.w(), "\t%s%s $%d, %s\n", op, ts, imm, dst)
		return
	}
	// The count must be saved in CL before copying the value: the allocator
	// may place the count and the result in the same register.
	shift := t.intOperand(ins.Arg[1], ir.Kw, f, t.operandScratch(ir.Kw, false))
	if shift != "%ecx" {
		fmt.Fprintf(t.w(), "\tmovl %s, %%ecx\n", shift)
	}
	src := t.intOperand(ins.Arg[0], ins.Cls, f, t.operandScratch(ins.Cls, false))
	fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", ts, src, dst)
	fmt.Fprintf(t.w(), "\t%s%s %%cl, %s\n", op, ts, dst)
}

func (t *AMD64Target) intCmpFlags(ins ir.Instruction, f *ir.Function) (string, bool) {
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
		return "", false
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
	if src2 == "$0" && !strings.HasPrefix(src1, "$") && !strings.Contains(src1, "(") {
		// test clears CF/OF, exactly like a comparison against zero.
		fmt.Fprintf(t.w(), "\ttest%s %s, %s\n", t.suffix(ins.Cls), src1, src1)
	} else {
		fmt.Fprintf(t.w(), "\tcmp%s %s, %s\n", t.suffix(ins.Cls), src2, src1)
	}
	return cond, true
}

func (t *AMD64Target) emitIntCmp(ins ir.Instruction, f *ir.Function) {
	cond, ok := t.intCmpFlags(ins, f)
	if !ok {
		return
	}
	dst := t.Reg32Name(ins.To, ir.Kw, f)
	dst8 := "%al"
	if ins.To.Kind == ir.RReg {
		dst8 = "%" + t.Reg8(int(ins.To.Val))
	}
	fmt.Fprintf(t.w(), "\tset%s %s\n", cond, dst8)
	fmt.Fprintf(t.w(), "\tmovzbl %s, %s\n", dst8, dst)
}

func isIntCmp(op ir.Opcode) bool {
	switch op {
	case ir.Oceqw, ir.Ocnew, ir.Ocsltw, ir.Ocslew, ir.Ocsgtw, ir.Ocsgew,
		ir.Ocultw, ir.Oculew, ir.Ocugtw, ir.Ocugew,
		ir.Oceql, ir.Ocnel, ir.Ocsltl, ir.Ocslel, ir.Ocsgtl, ir.Ocsgel,
		ir.Ocultl, ir.Oculel, ir.Ocugtl, ir.Ocugel:
		return true
	}
	return false
}

func (t *AMD64Target) emitIntCmpJump(ins ir.Instruction, f *ir.Function, b, next *ir.Block) {
	cond, ok := t.intCmpFlags(ins, f)
	if !ok {
		return
	}
	if b.S1 == nil || b.S2 == nil {
		t.fail("amd64: conditional branch without both targets")
		return
	}
	if b.S1 == b.S2 {
		fmt.Fprintf(t.w(), "\tjmp .L%s_%d\n", f.Name, b.S1.Id)
		return
	}
	if b.S2 == next {
		fmt.Fprintf(t.w(), "\tj%s .L%s_%d\n", cond, f.Name, b.S1.Id)
		return
	}
	if b.S1 == next {
		fmt.Fprintf(t.w(), "\tj%s .L%s_%d\n", invertCondition(cond), f.Name, b.S2.Id)
		return
	}
	fmt.Fprintf(t.w(), "\tj%s .L%s_%d\n", cond, f.Name, b.S1.Id)
	fmt.Fprintf(t.w(), "\tjmp .L%s_%d\n", f.Name, b.S2.Id)
}

func invertCondition(cond string) string {
	switch cond {
	case "e":
		return "ne"
	case "ne":
		return "e"
	case "l":
		return "ge"
	case "ge":
		return "l"
	case "le":
		return "g"
	case "g":
		return "le"
	case "b":
		return "ae"
	case "ae":
		return "b"
	case "be":
		return "a"
	case "a":
		return "be"
	default:
		return cond
	}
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
	if ins.Arg[0].Kind == ir.RInt || ins.Arg[0].Kind == ir.RCon {
		imm := t.intOperand(ins.Arg[0], ir.Kw, f, t.operandScratch(ir.Kw, false))
		fmt.Fprintf(t.w(), "\tmovl %s, %%r11d\n", imm)
		switch srcCls {
		case ir.Kb:
			src = "%r11b"
		case ir.Kh:
			src = "%r11w"
		default:
			src = "%r11d"
		}
	}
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
		// A 32-bit move into a 32-bit register zero-extends the upper half,
		// so use the destination's word spelling even for a long result.
		fmt.Fprintf(t.w(), "\tmovl %s, %s\n", src, t.Reg32Name(ins.To, ir.Kw, f))
	}
}

func (t *AMD64Target) emitFloatConv(ins ir.Instruction, f *ir.Function) {
	srcCls := ir.Ks
	cmd := "cvtss2sd"
	if ins.Op == ir.Otruncd {
		srcCls = ir.Kd
		cmd = "cvtsd2ss"
	}
	src := t.floatOperand(ins.Arg[0], srcCls, f, scratchFPR)
	dst := t.reg(ins.To, ins.Cls, f)
	fmt.Fprintf(t.w(), "\t%s %s, %s\n", cmd, src, dst)
}

// emitCast implements QBE's same-size bitcast between integer and floating
// point representations.
func (t *AMD64Target) emitCast(ins ir.Instruction, f *ir.Function) {
	dst := t.reg(ins.To, ins.Cls, f)
	switch ins.Cls {
	case ir.Ks:
		src := t.intRegOperand(ins.Arg[0], ir.Kw, f, scratchGPR)
		fmt.Fprintf(t.w(), "\tmovd %s, %s\n", src, dst)
	case ir.Kd:
		src := t.intRegOperand(ins.Arg[0], ir.Kl, f, scratchGPR)
		fmt.Fprintf(t.w(), "\tmovq %s, %s\n", src, dst)
	case ir.Kw:
		src := t.floatOperand(ins.Arg[0], ir.Ks, f, scratchFPR)
		fmt.Fprintf(t.w(), "\tmovd %s, %s\n", src, dst)
	case ir.Kl:
		src := t.floatOperand(ins.Arg[0], ir.Kd, f, scratchFPR)
		fmt.Fprintf(t.w(), "\tmovq %s, %s\n", src, dst)
	default:
		t.fail("amd64: unsupported cast class %s", ins.Cls)
	}
}

func (t *AMD64Target) emitFpToInt(ins ir.Instruction, f *ir.Function) {
	srcCls := ir.Ks
	if ins.Op == ir.Odtosi || ins.Op == ir.Odtoui {
		srcCls = ir.Kd
	}
	src := t.floatOperand(ins.Arg[0], srcCls, f, scratchFPR)
	dst := t.reg(ins.To, ins.Cls, f)
	sfx := "ss"
	if srcCls == ir.Kd {
		sfx = "sd"
	}
	unsigned := ins.Op == ir.Ostoui || ins.Op == ir.Odtoui
	if !unsigned {
		if ins.Cls == ir.Kl {
			fmt.Fprintf(t.w(), "\tcvtt%s2siq %s, %s\n", sfx, src, dst)
		} else {
			fmt.Fprintf(t.w(), "\tcvtt%s2sil %s, %s\n", sfx, src, dst)
		}
		return
	}
	// Convert through a signed 64-bit value so word results can use the
	// full unsigned 32-bit range.
	if ins.Cls == ir.Kl {
		fmt.Fprintf(t.w(), "\tcvtt%s2siq %s, %s\n", sfx, src, dst)
		return
	}
	fmt.Fprintf(t.w(), "\tcvtt%s2siq %s, %%rax\n", sfx, src)
	fmt.Fprintf(t.w(), "\tmovl %%eax, %s\n", dst)
}

func (t *AMD64Target) emitIntToFp(ins ir.Instruction, f *ir.Function) {
	sfx := "ss"
	if ins.Cls == ir.Kd {
		sfx = "sd"
	}
	dst := t.reg(ins.To, ins.Cls, f)
	switch ins.Op {
	case ir.Oswtof:
		src := t.intRegOperand(ins.Arg[0], ir.Kw, f, scratchGPR)
		fmt.Fprintf(t.w(), "\tcvtsi2%sl %s, %s\n", sfx, src, dst)
	case ir.Ouwtof:
		src := t.intRegOperand(ins.Arg[0], ir.Kw, f, scratchGPR)
		fmt.Fprintf(t.w(), "\tmovl %s, %%eax\n", src)
		fmt.Fprintf(t.w(), "\tcvtsi2%sq %%rax, %s\n", sfx, dst)
	case ir.Osltof:
		src := t.intRegOperand(ins.Arg[0], ir.Kl, f, scratchGPR)
		fmt.Fprintf(t.w(), "\tcvtsi2%sq %s, %s\n", sfx, src, dst)
	case ir.Oultof:
		t.emitUltof(ins, sfx, dst, f)
	}
}

// emitUltof converts an unsigned 64-bit value to float or double. For the
// upper half of the range it halves the value (keeping the low bit so rounding
// is unchanged), converts to signed, then doubles the result.
func (t *AMD64Target) emitUltof(ins ir.Instruction, sfx, dst string, f *ir.Function) {
	src := t.intRegOperand(ins.Arg[0], ir.Kl, f, scratchGPR)
	if src != scratchGPR {
		fmt.Fprintf(t.w(), "\tmovq %s, %s\n", src, scratchGPR)
		src = scratchGPR
	}
	id := t.labelSeq
	t.labelSeq++
	fmt.Fprintf(t.w(), "\ttestq %s, %s\n", src, src)
	fmt.Fprintf(t.w(), "\tjns .Lutof_low_%d\n", id)
	fmt.Fprintf(t.w(), "\tmovq %s, %%rax\n", src)
	fmt.Fprintf(t.w(), "\tshrq $1, %%rax\n")
	fmt.Fprintf(t.w(), "\tmovq %s, %%rdx\n", src)
	fmt.Fprintf(t.w(), "\tandq $1, %%rdx\n")
	fmt.Fprintf(t.w(), "\torq %%rdx, %%rax\n")
	fmt.Fprintf(t.w(), "\tcvtsi2%sq %%rax, %s\n", sfx, dst)
	fmt.Fprintf(t.w(), "\tadd%s %s, %s\n", sfx, dst, dst)
	fmt.Fprintf(t.w(), "\tjmp .Lutof_done_%d\n", id)
	fmt.Fprintf(t.w(), ".Lutof_low_%d:\n", id)
	fmt.Fprintf(t.w(), "\tcvtsi2%sq %s, %s\n", sfx, src, dst)
	fmt.Fprintf(t.w(), ".Lutof_done_%d:\n", id)
}

func (t *AMD64Target) emitFloatNeg(ins ir.Instruction, f *ir.Function) {
	dst := t.reg(ins.To, ins.Cls, f)
	src := t.floatOperand(ins.Arg[0], ins.Cls, f, scratchFPR)
	if src != dst {
		fmt.Fprintf(t.w(), "\t%s %s, %s\n", t.mov(ins.Cls), src, dst)
	}
	if ins.Cls == ir.Ks {
		fmt.Fprintf(t.w(), "\tmovl $2147483648, %%r11d\n")
		fmt.Fprintf(t.w(), "\tmovd %%r11d, %s\n", scratchFPR2)
		fmt.Fprintf(t.w(), "\txorps %s, %s\n", scratchFPR2, dst)
		return
	}
	fmt.Fprintf(t.w(), "\tmovabsq $9223372036854775808, %%r11\n")
	fmt.Fprintf(t.w(), "\tmovq %%r11, %s\n", scratchFPR2)
	fmt.Fprintf(t.w(), "\txorpd %s, %s\n", scratchFPR2, dst)
}

// emitTlsAddr loads the address of a local thread-local object using the
// local-exec model: the thread pointer plus the link-time TLS offset.
func (t *AMD64Target) emitTlsAddr(ins ir.Instruction, f *ir.Function) {
	sym := t.formatRef(ins.Arg[0], ir.Kl, f)
	dst := t.formatRef(ins.To, ir.Kl, f)
	fmt.Fprintf(t.w(), "\tmovq %%fs:0, %%rax\n")
	fmt.Fprintf(t.w(), "\taddq %s@gottpoff(%%rip), %%rax\n", sym)
	if dst != "%rax" {
		fmt.Fprintf(t.w(), "\tmovq %%rax, %s\n", dst)
	}
}

// emitAlloc performs a dynamic stack allocation. The size is rounded up to
// 16 bytes so the stack stays call-aligned; the allocated block lives below
// the current frame until the function returns.
func (t *AMD64Target) emitAlloc(ins ir.Instruction, f *ir.Function) {
	size := t.intOperand(ins.Arg[0], ir.Kl, f, scratchGPR2)
	if strings.HasPrefix(size, "$") {
		n := t.immValue(ins.Arg[0], f)
		if n < 0 {
			t.fail("amd64: negative alloc size")
			return
		}
		n = (n + 15) &^ 15
		if n > 2147483647 {
			fmt.Fprintf(t.w(), "\tmovabsq $%d, %%rax\n", n)
			fmt.Fprintf(t.w(), "\tsubq %%rax, %%rsp\n")
		} else {
			fmt.Fprintf(t.w(), "\tsubq $%d, %%rsp\n", n)
		}
	} else {
		if size != scratchGPR2 {
			fmt.Fprintf(t.w(), "\tmovq %s, %s\n", size, scratchGPR2)
		}
		fmt.Fprintf(t.w(), "\taddq $15, %s\n", scratchGPR2)
		fmt.Fprintf(t.w(), "\tandq $-16, %s\n", scratchGPR2)
		fmt.Fprintf(t.w(), "\tsubq %s, %%rsp\n", scratchGPR2)
	}
	if ins.To.Kind == ir.RReg {
		fmt.Fprintf(t.w(), "\tmovq %%rsp, %s\n", t.reg(ins.To, ir.Kl, f))
	}
}

// emitBlit copies Arg[2] bytes from Arg[0] to Arg[1] with memmove semantics.
// It uses only emitter scratch registers (RAX, RCX, RDX, R11).
func (t *AMD64Target) emitBlit(ins ir.Instruction, f *ir.Function) {
	nval, haveN := t.constInt(ins.Arg[2], f)
	if haveN && nval == 0 {
		return
	}
	if haveN && nval < 0 {
		t.fail("amd64: negative blit size")
		return
	}
	src := t.intRegOperand(ins.Arg[0], ir.Kl, f, scratchGPR)
	dst := t.intRegOperand(ins.Arg[1], ir.Kl, f, scratchGPR2)
	fmt.Fprintf(t.w(), "\tmovq %s, %s\n", src, scratchGPR)
	fmt.Fprintf(t.w(), "\tmovq %s, %s\n", dst, scratchGPR2)

	// rep movsb needs rsi/rdi/rcx and a direction decision. Preserve the
	// caller-visible registers around the copy.
	for _, reg := range []string{"%rsi", "%rdi", "%rcx", "%rdx"} {
		fmt.Fprintf(t.w(), "\tpushq %s\n", reg)
	}
	if haveN {
		if nval > 2147483647 {
			fmt.Fprintf(t.w(), "\tmovabsq $%d, %%rcx\n", nval)
		} else {
			fmt.Fprintf(t.w(), "\tmovq $%d, %%rcx\n", nval)
		}
	} else {
		n := t.intOperand(ins.Arg[2], ir.Kl, f, "%rcx")
		if n != "%rcx" {
			fmt.Fprintf(t.w(), "\tmovq %s, %%rcx\n", n)
		}
	}
	fmt.Fprintf(t.w(), "\tmovq %s, %%rsi\n", scratchGPR)
	fmt.Fprintf(t.w(), "\tmovq %s, %%rdi\n", scratchGPR2)
	id := t.labelSeq
	t.labelSeq++
	fmt.Fprintf(t.w(), "\tcmpq %%rsi, %%rdi\n")
	fmt.Fprintf(t.w(), "\tjbe .Lblit_fwd_%d\n", id)
	fmt.Fprintf(t.w(), "\tleaq (%%rsi,%%rcx), %%rdx\n")
	fmt.Fprintf(t.w(), "\tcmpq %%rdx, %%rdi\n")
	fmt.Fprintf(t.w(), "\tjae .Lblit_fwd_%d\n", id)
	fmt.Fprintf(t.w(), "\tleaq -1(%%rsi,%%rcx), %%rsi\n")
	fmt.Fprintf(t.w(), "\tleaq -1(%%rdi,%%rcx), %%rdi\n")
	fmt.Fprintf(t.w(), "\tstd\n")
	fmt.Fprintf(t.w(), "\trep movsb\n")
	fmt.Fprintf(t.w(), "\tcld\n")
	fmt.Fprintf(t.w(), "\tjmp .Lblit_done_%d\n", id)
	fmt.Fprintf(t.w(), ".Lblit_fwd_%d:\n", id)
	fmt.Fprintf(t.w(), "\trep movsb\n")
	fmt.Fprintf(t.w(), ".Lblit_done_%d:\n", id)
	for _, reg := range []string{"%rdx", "%rcx", "%rdi", "%rsi"} {
		fmt.Fprintf(t.w(), "\tpopq %s\n", reg)
	}
}

// emitBlitForward copies a constant-size, non-overlapping ABI blit with
// inline word moves. Large copies fall back to the overlap-safe sequence.
func (t *AMD64Target) emitBlitForward(ins ir.Instruction, f *ir.Function) {
	n, ok := t.constInt(ins.Arg[2], f)
	if !ok || n < 0 {
		t.emitBlit(ins, f)
		return
	}
	if n == 0 {
		return
	}
	if n > 64 {
		t.emitBlit(ins, f)
		return
	}
	src := t.intRegOperand(ins.Arg[0], ir.Kl, f, scratchGPR)
	dst := t.intRegOperand(ins.Arg[1], ir.Kl, f, scratchGPR2)
	if src != scratchGPR {
		fmt.Fprintf(t.w(), "\tmovq %s, %s\n", src, scratchGPR)
	}
	if dst != scratchGPR2 {
		fmt.Fprintf(t.w(), "\tmovq %s, %s\n", dst, scratchGPR2)
	}
	off := int64(0)
	for n-off >= 8 {
		fmt.Fprintf(t.w(), "\tmovq %d(%s), %%rdx\n", off, scratchGPR)
		fmt.Fprintf(t.w(), "\tmovq %%rdx, %d(%s)\n", off, scratchGPR2)
		off += 8
	}
	rem := n - off
	if rem >= 4 {
		fmt.Fprintf(t.w(), "\tmovl %d(%s), %%edx\n", off, scratchGPR)
		fmt.Fprintf(t.w(), "\tmovl %%edx, %d(%s)\n", off, scratchGPR2)
		off += 4
		rem -= 4
	}
	if rem >= 2 {
		fmt.Fprintf(t.w(), "\tmovw %d(%s), %%dx\n", off, scratchGPR)
		fmt.Fprintf(t.w(), "\tmovw %%dx, %d(%s)\n", off, scratchGPR2)
		off += 2
		rem -= 2
	}
	if rem == 1 {
		fmt.Fprintf(t.w(), "\tmovb %d(%s), %%dl\n", off, scratchGPR)
		fmt.Fprintf(t.w(), "\tmovb %%dl, %d(%s)\n", off, scratchGPR2)
	}
}

func (t *AMD64Target) constInt(r ir.Ref, f *ir.Function) (int64, bool) {
	switch r.Kind {
	case ir.RInt:
		return int64(int32(r.Val)), true
	case ir.RCon:
		return int64(f.Constants[r.Val].Val), true
	}
	return 0, false
}

// emitVaarg fetches the next value from a System V va_list. Integer values
// come from the 48-byte GP save area, floats from the 176-byte SSE save area,
// and both fall back to the overflow argument area.
func (t *AMD64Target) emitVaarg(ins ir.Instruction, f *ir.Function) {
	ap := t.intOperand(ins.Arg[0], ir.Kl, f, scratchGPR)
	fmt.Fprintf(t.w(), "\tmovq %s, %%rcx\n", ap)
	dst := t.reg(ins.To, ins.Cls, f)
	off := 0
	limit, inc := 48, 8
	if ins.Cls.IsFloat() {
		off = 4
		limit, inc = 176, 16
	}
	id := t.labelSeq
	t.labelSeq++
	fmt.Fprintf(t.w(), "\tmovl %d(%%rcx), %%eax\n", off)
	fmt.Fprintf(t.w(), "\tcmpl $%d, %%eax\n", limit)
	fmt.Fprintf(t.w(), "\tjb .Lvaarg_reg_%d\n", id)
	fmt.Fprintf(t.w(), "\tmovq 8(%%rcx), %%rdx\n")
	fmt.Fprintf(t.w(), "\tleaq 8(%%rdx), %%r11\n")
	fmt.Fprintf(t.w(), "\tmovq %%r11, 8(%%rcx)\n")
	fmt.Fprintf(t.w(), "\t%s (%%rdx), %s\n", t.mov(ins.Cls), dst)
	fmt.Fprintf(t.w(), "\tjmp .Lvaarg_done_%d\n", id)
	fmt.Fprintf(t.w(), ".Lvaarg_reg_%d:\n", id)
	fmt.Fprintf(t.w(), "\tmovq 16(%%rcx), %%rdx\n")
	fmt.Fprintf(t.w(), "\taddq %%rax, %%rdx\n")
	fmt.Fprintf(t.w(), "\taddl $%d, %%eax\n", inc)
	fmt.Fprintf(t.w(), "\tmovl %%eax, %d(%%rcx)\n", off)
	fmt.Fprintf(t.w(), "\t%s (%%rdx), %s\n", t.mov(ins.Cls), dst)
	fmt.Fprintf(t.w(), ".Lvaarg_done_%d:\n", id)
}

func (t *AMD64Target) emitLoad(ins ir.Instruction, f *ir.Function) {
	dst := t.reg(ins.To, ins.Cls, f)
	addr := t.addr(ins.Arg[0], ins.Off, f)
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
	addr := t.addr(ins.Arg[1], ins.Off, f)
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
