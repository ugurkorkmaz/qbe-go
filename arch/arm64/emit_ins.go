package arm64

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/ir"
)

// emitIns handles the delayed-comparison state machine and otherwise emits
// the instruction immediately. A delayed comparison is safe only when ABI0
// marked it with FuseCmp: one use, immediately before the branch.
func (t *ARM64Target) emitIns(ins ir.Instruction, f *ir.Function) {
	// Delaying a comparison is only safe when ABI0 marked it as a
	// single-use comparison immediately preceding the branch.
	if isComparison(ins.Op) {
		t.flushPendingCmp(f)
		if ins.FuseCmp {
			t.PendingCmp = &ins
			return
		}
		t.emitInsDirect(ins, f)
		return
	}

	if t.PendingCmp != nil {
		if ins.Arg[0] == t.PendingCmp.To || ins.Arg[1] == t.PendingCmp.To || ins.Arg[2] == t.PendingCmp.To {
			t.flushPendingCmp(f)
		}
	}

	t.emitInsDirect(ins, f)
}

// emitInsDirect maps one IR opcode to ARM64 assembly. Unsupported opcodes
// are recorded in t.err; they are never silently treated as a no-op.
func (t *ARM64Target) emitInsDirect(ins ir.Instruction, f *ir.Function) {
	switch ins.Op {
	case ir.Onop:
		return
	case ir.Oadd:
		t.emitBinop("add", ins, f)
	case ir.Osub:
		t.emitBinop("sub", ins, f)
	case ir.Omul:
		t.emitBinop("mul", ins, f)
	case ir.Odiv:
		t.emitBinop("sdiv", ins, f)
	case ir.Oudiv:
		t.emitBinop("udiv", ins, f)
	case ir.Orem, ir.Ourem:
		t.emitModulo(ins, f)
	case ir.Oand:
		t.emitBinop("and", ins, f)
	case ir.Oor:
		t.emitBinop("orr", ins, f)
	case ir.Oxor:
		t.emitBinop("eor", ins, f)
	case ir.Osar:
		t.emitBinop("asr", ins, f)
	case ir.Oshr:
		t.emitBinop("lsr", ins, f)
	case ir.Oshl:
		t.emitBinop("lsl", ins, f)
	case ir.Ocopy:
		t.emitCopy(ins, f)
	case ir.Oload:
		t.emitMem("ldr", t.formatRef(ins.To, ins.Cls, f), ins.Arg[0], ins.Off, ins.Cls, f)
	case ir.Oloadsb:
		t.emitMem("ldrsb", t.formatRef(ins.To, ins.Cls, f), ins.Arg[0], ins.Off, ins.Cls, f)
	case ir.Oloadsh:
		t.emitMem("ldrsh", t.formatRef(ins.To, ins.Cls, f), ins.Arg[0], ins.Off, ins.Cls, f)
	case ir.Oloadsw:
		t.emitMem("ldrsw", t.formatRef(ins.To, ir.Kl, f), ins.Arg[0], ins.Off, ir.Kl, f)
	case ir.Oloadub:
		t.emitMem("ldrb", t.formatRef(ins.To, ir.Kw, f), ins.Arg[0], ins.Off, ir.Kw, f)
	case ir.Oloaduh:
		t.emitMem("ldrh", t.formatRef(ins.To, ir.Kw, f), ins.Arg[0], ins.Off, ir.Kw, f)
	case ir.Oloaduw:
		t.emitMem("ldr", t.formatRef(ins.To, ir.Kw, f), ins.Arg[0], ins.Off, ir.Kw, f)
	case ir.Ostoreb:
		t.emitStore("strb", ins.Arg[0], ins.Arg[1], ir.Kw, ins.Off, f)
	case ir.Ostoreh:
		t.emitStore("strh", ins.Arg[0], ins.Arg[1], ir.Kw, ins.Off, f)
	case ir.Ostorew:
		t.emitStore("str", ins.Arg[0], ins.Arg[1], ir.Kw, ins.Off, f)
	case ir.Ostorel:
		t.emitStore("str", ins.Arg[0], ins.Arg[1], ir.Kl, ins.Off, f)
	case ir.Ostores:
		t.emitStore("str", ins.Arg[0], ins.Arg[1], ir.Ks, ins.Off, f)
	case ir.Ostored:
		t.emitStore("str", ins.Arg[0], ins.Arg[1], ir.Kd, ins.Off, f)
	case ir.Oextsb, ir.Oextub, ir.Oextsh, ir.Oextuh, ir.Oextsw, ir.Oextuw:
		t.emitExt(ins, f)
	case ir.Oexts:
		dst := t.formatRef(ins.To, ir.Kd, f)
		src := t.floatOperand(ins.Arg[0], ir.Ks, f, scratchFPR0)
		fmt.Fprintf(t.w(), "\tfcvt %s, %s\n", dst, src)
	case ir.Otruncd:
		dst := t.formatRef(ins.To, ir.Ks, f)
		src := t.floatOperand(ins.Arg[0], ir.Kd, f, scratchFPR0)
		fmt.Fprintf(t.w(), "\tfcvt %s, %s\n", dst, src)
	case ir.Ostosi, ir.Ostoui, ir.Odtosi, ir.Odtoui:
		t.emitFpToInt(ins, f)
	case ir.Oswtof, ir.Ouwtof, ir.Osltof, ir.Oultof:
		t.emitIntToFp(ins, f)
	case ir.Ocast:
		t.emitCast(ins, f)
	case ir.Omadd, ir.Omsub:
		t.emitMadd(ins, f)
	case ir.Oblit:
		t.emitBlit(ins, f)
	case ir.Otlsaddr:
		t.emitTlsAddr(ins, f)
	case ir.Ocall:
		t.flushPendingCmp(f)
		if ins.Arg[0].Kind == ir.RReg {
			fmt.Fprintf(t.w(), "\tblr %s\n", t.formatRef(ins.Arg[0], ir.Kl, f))
		} else {
			fmt.Fprintf(t.w(), "\tbl %s\n", t.formatRef(ins.Arg[0], ir.Kl, f))
		}
	case ir.Oalloc4, ir.Oalloc8, ir.Oalloc16:
		cfg := map[ir.Opcode]int{ir.Oalloc4: 4, ir.Oalloc8: 8, ir.Oalloc16: 16}
		t.emitAlloc(ins, cfg[ins.Op], f)
	case ir.Oceqw, ir.Oceql, ir.Oceqs, ir.Oceqd:
		t.emitCmp("eq", ins, f)
	case ir.Ocnew, ir.Ocnel, ir.Ocnes, ir.Ocned:
		t.emitCmp("ne", ins, f)
	case ir.Ocsltw, ir.Ocsltl:
		t.emitCmp("lt", ins, f)
	case ir.Ocslew, ir.Ocslel:
		t.emitCmp("le", ins, f)
	case ir.Ocsgtw, ir.Ocsgtl:
		t.emitCmp("gt", ins, f)
	case ir.Ocsgew, ir.Ocsgel:
		t.emitCmp("ge", ins, f)
	case ir.Ocultw, ir.Ocultl:
		t.emitCmp("lo", ins, f)
	case ir.Oculew, ir.Oculel:
		t.emitCmp("ls", ins, f)
	case ir.Ocugtw, ir.Ocugtl:
		t.emitCmp("hi", ins, f)
	case ir.Ocugew, ir.Ocugel:
		t.emitCmp("hs", ins, f)
	case ir.Oclts, ir.Ocltd:
		t.emitCmp("mi", ins, f)
	case ir.Ocles, ir.Ocled:
		t.emitCmp("ls", ins, f)
	case ir.Ocgts, ir.Ocgtd:
		t.emitCmp("gt", ins, f)
	case ir.Ocges, ir.Ocged:
		t.emitCmp("ge", ins, f)
	case ir.Ocos, ir.Ocod:
		t.emitCmp("vc", ins, f)
	case ir.Ocuos, ir.Ocuod:
		t.emitCmp("vs", ins, f)
	case ir.Oneg:
		dst := t.formatRef(ins.To, ins.Cls, f)
		if ins.Cls.IsFloat() {
			src := t.floatOperand(ins.Arg[0], ins.Cls, f, scratchFPR0)
			fmt.Fprintf(t.w(), "\tfneg %s, %s\n", dst, src)
		} else {
			src := t.intOperand(ins.Arg[0], ins.Cls, f, scratchGPR0)
			fmt.Fprintf(t.w(), "\tneg %s, %s\n", dst, src)
		}
	default:
		if t.err == nil {
			t.err = fmt.Errorf("arm64: unsupported opcode %s", ins.Op)
		}
		fmt.Fprintf(t.w(), "\t// unsupported op %s\n", ins.Op)
	}
}

// emitCopy implements assignment. It handles symbols, constants, frame and
// stack-argument addresses, GPR moves, and FPR moves.
func (t *ARM64Target) emitCopy(ins ir.Instruction, f *ir.Function) {
	dst := t.formatRef(ins.To, ins.Cls, f)
	src := ins.Arg[0]
	if src.Kind == ir.RUndef {
		return
	}

	if src.Kind == ir.RSym {
		t.emitSymAddr(dst, t.formatRef(src, ins.Cls, f))
		return
	}

	if src.Kind == ir.RFrame {
		dist := int(src.Val)
		if dist == 0 {
			fmt.Fprintf(t.w(), "\tmov %s, x29\n", dst)
		} else if dist <= 4095 {
			fmt.Fprintf(t.w(), "\tadd %s, x29, #-%d\n", dst, dist)
		} else {
			fmt.Fprintf(t.w(), "\tmov x16, #%d\n", dist&0xffff)
			if dist > 0xffff {
				fmt.Fprintf(t.w(), "\tmovk x16, #%d, lsl #16\n", (dist>>16)&0xffff)
			}
			fmt.Fprintf(t.w(), "\tsub %s, x29, x16\n", dst)
		}
		return
	}

	if src.Kind == ir.RArg {
		off := t.prologueSize(f) + int(src.Val)
		if off <= 4095 {
			fmt.Fprintf(t.w(), "\tadd %s, x29, #%d\n", dst, off)
		} else {
			fmt.Fprintf(t.w(), "\tmov x16, #%d\n", off&0xffff)
			if off > 0xffff {
				fmt.Fprintf(t.w(), "\tmovk x16, #%d, lsl #16\n", (off>>16)&0xffff)
			}
			fmt.Fprintf(t.w(), "\tadd %s, x29, x16\n", dst)
		}
		return
	}

	if src.Kind == ir.RCon || src.Kind == ir.RInt {
		val := uint64(src.Val)
		if src.Kind == ir.RCon {
			val = f.Constants[src.Val].Val
		}
		if ins.Cls.IsFloat() {
			if ins.Cls == ir.Ks {
				t.emitMoveImm("w16", val, false)
				fmt.Fprintf(t.w(), "\tfmov %s, w16\n", dst)
			} else {
				t.emitMoveImm("x16", val, true)
				fmt.Fprintf(t.w(), "\tfmov %s, x16\n", dst)
			}
			return
		}
		t.emitMoveImm(dst, val, ins.Cls == ir.Kl)
		return
	}

	srcReg := t.formatRef(src, ins.Cls, f)
	if dst != srcReg {
		if ins.Cls.IsFloat() {
			fmt.Fprintf(t.w(), "\tfmov %s, %s\n", dst, srcReg)
		} else {
			fmt.Fprintf(t.w(), "\tmov %s, %s\n", dst, srcReg)
		}
	}
}

// emitStore writes a value using the store width implied by cls. Constants
// are materialized before the store so the assembler never sees an invalid
// immediate operand.
func (t *ARM64Target) emitStore(cmd string, value, addr ir.Ref, cls ir.Class, off int32, f *ir.Function) {
	src := ""
	if cls.IsFloat() {
		src = t.floatOperand(value, cls, f, scratchFPR0)
	} else {
		// emitMem may use x16 to materialize the address. Keep the value in
		// a different scratch register so a constant or symbol value cannot
		// be clobbered before the store executes.
		src = t.intOperand(value, cls, f, scratchGPR1)
	}
	t.emitMem(cmd, src, addr, off, cls, f)
}

// emitExt lowers sign/zero extension pseudo-ops (extsb, extub, ...).
func (t *ARM64Target) emitExt(ins ir.Instruction, f *ir.Function) {
	dst := t.formatRef(ins.To, ins.Cls, f)
	src := t.intOperand(ins.Arg[0], ir.Kw, f, scratchGPR0)

	switch ins.Op {
	case ir.Oextsb:
		fmt.Fprintf(t.w(), "\tsxtb %s, %s\n", dst, src)
	case ir.Oextub:
		fmt.Fprintf(t.w(), "\tuxtb %s, %s\n", dst, src)
	case ir.Oextsh:
		fmt.Fprintf(t.w(), "\tsxth %s, %s\n", dst, src)
	case ir.Oextuh:
		fmt.Fprintf(t.w(), "\tuxth %s, %s\n", dst, src)
	case ir.Oextsw:
		fmt.Fprintf(t.w(), "\tsxtw %s, %s\n", t.formatRef(ins.To, ir.Kl, f), src)
	case ir.Oextuw:
		fmt.Fprintf(t.w(), "\tmov %s, %s\n", t.formatRef(ins.To, ir.Kw, f), src)
	}
}

// emitCast implements QBE's cast (a same-size bitcast). It selects fmov or
// mov based on whether the source/destination are FPRs or GPRs.
func (t *ARM64Target) emitCast(ins ir.Instruction, f *ir.Function) {
	// QBE's cast is a bitcast between same-sized integer and floating
	// point representations.
	srcRef := ins.Arg[0]
	srcFPR := srcRef.Kind == ir.RReg && srcRef.Val >= V0 && srcRef.Val < V0+32
	dstFPR := ins.To.Kind == ir.RReg && ins.To.Val >= V0 && ins.To.Val < V0+32

	switch {
	case dstFPR && !srcFPR:
		if ins.Cls == ir.Ks {
			src := t.intOperand(srcRef, ir.Kw, f, scratchGPR0)
			fmt.Fprintf(t.w(), "\tfmov %s, %s\n", t.formatRef(ins.To, ir.Ks, f), src)
		} else {
			src := t.intOperand(srcRef, ir.Kl, f, scratchGPR0)
			fmt.Fprintf(t.w(), "\tfmov %s, %s\n", t.formatRef(ins.To, ir.Kd, f), src)
		}
	case !dstFPR && srcFPR:
		if ins.Cls == ir.Kw {
			src := t.floatOperand(srcRef, ir.Ks, f, scratchFPR0)
			fmt.Fprintf(t.w(), "\tfmov %s, %s\n", t.formatRef(ins.To, ir.Kw, f), src)
		} else {
			src := t.floatOperand(srcRef, ir.Kd, f, scratchFPR0)
			fmt.Fprintf(t.w(), "\tfmov %s, %s\n", t.formatRef(ins.To, ir.Kl, f), src)
		}
	default:
		dst := t.formatRef(ins.To, ins.Cls, f)
		src := t.intOperand(srcRef, ins.Cls, f, scratchGPR0)
		if dst != src {
			if ins.Cls.IsFloat() || srcFPR {
				fmt.Fprintf(t.w(), "\tfmov %s, %s\n", dst, src)
			} else {
				fmt.Fprintf(t.w(), "\tmov %s, %s\n", dst, src)
			}
		}
	}
}

// emitFpToInt converts float/double to signed or unsigned integer with
// fcvtzs/fcvtzu. The source class comes from the opcode; the destination
// class comes from the instruction.
func (t *ARM64Target) emitFpToInt(ins ir.Instruction, f *ir.Function) {
	srcCls := ir.Ks
	switch ins.Op {
	case ir.Odtosi, ir.Odtoui:
		srcCls = ir.Kd
	}
	cmd := "fcvtzs"
	if ins.Op == ir.Ostoui || ins.Op == ir.Odtoui {
		cmd = "fcvtzu"
	}
	src := t.floatOperand(ins.Arg[0], srcCls, f, scratchFPR0)
	fmt.Fprintf(t.w(), "\t%s %s, %s\n",
		cmd, t.formatRef(ins.To, ins.Cls, f), src)
}

// emitIntToFp converts signed/unsigned integers to float/double with
// scvtf/ucvtf. Source width is word or long; destination class selects s or d.
func (t *ARM64Target) emitIntToFp(ins ir.Instruction, f *ir.Function) {
	srcCls := ir.Kw
	switch ins.Op {
	case ir.Osltof, ir.Oultof:
		srcCls = ir.Kl
	}
	cmd := "scvtf"
	if ins.Op == ir.Ouwtof || ins.Op == ir.Oultof {
		cmd = "ucvtf"
	}
	src := t.intOperand(ins.Arg[0], srcCls, f, scratchGPR0)
	fmt.Fprintf(t.w(), "\t%s %s, %s\n",
		cmd, t.formatRef(ins.To, ins.Cls, f), src)
}

// emitMadd emits a fused multiply-add/subtract:
//
//	madd dst, a, b, c  => dst = a*b + c
//	msub dst, a, b, c  => dst = c - a*b
func (t *ARM64Target) emitMadd(ins ir.Instruction, f *ir.Function) {
	dst := t.formatRef(ins.To, ins.Cls, f)
	a := t.intOperand(ins.Arg[0], ins.Cls, f, scratchGPR0)
	b := t.intOperand(ins.Arg[1], ins.Cls, f, scratchGPR1)
	c := t.intOperand(ins.Arg[2], ins.Cls, f, scratchGPR2)

	cmd := "madd"
	if ins.Op == ir.Omsub {
		cmd = "msub"
	}
	fmt.Fprintf(t.w(), "\t%s %s, %s, %s, %s\n", cmd, dst, a, b, c)
}

// emitBlit emits an overlap-safe byte copy (memmove semantics).
//
// It reserves x16=source, x17=destination, x15=count, x14=byte scratch.
// If destination > source, the loop copies backwards; otherwise it copies
// forwards. Example:
//
//	blit %src, %dst, 11
func (t *ARM64Target) emitBlit(ins ir.Instruction, f *ir.Function) {
	src := t.intOperand(ins.Arg[0], ir.Kl, f, scratchGPR0)
	dst := t.intOperand(ins.Arg[1], ir.Kl, f, scratchGPR1)

	if src != t.scratchGPR(ir.Kl, scratchGPR0) {
		fmt.Fprintf(t.w(), "\tmov x16, %s\n", src)
	}
	if dst != t.scratchGPR(ir.Kl, scratchGPR1) {
		fmt.Fprintf(t.w(), "\tmov x17, %s\n", dst)
	}

	if ins.Arg[2].Kind == ir.RCon || ins.Arg[2].Kind == ir.RInt {
		val := uint64(ins.Arg[2].Val)
		if ins.Arg[2].Kind == ir.RCon {
			val = f.Constants[ins.Arg[2].Val].Val
		}
		t.emitMoveImm("x15", val, true)
	} else {
		count := t.formatRef(ins.Arg[2], ir.Kl, f)
		if count != "x15" {
			fmt.Fprintf(t.w(), "\tmov x15, %s\n", count)
		}
	}

	t.blitSeq++
	lbl := ".L"
	if t.Apple {
		lbl = "L"
	}
	fwd := fmt.Sprintf("%sblit_fwd_%d", lbl, t.blitSeq)
	back := fmt.Sprintf("%sblit_back_%d", lbl, t.blitSeq)
	backLoop := fmt.Sprintf("%sblit_back_loop_%d", lbl, t.blitSeq)
	done := fmt.Sprintf("%sblit_done_%d", lbl, t.blitSeq)

	fmt.Fprintf(t.w(), "\tcbz x15, %s\n", done)
	fmt.Fprintf(t.w(), "\tcmp x17, x16\n")
	fmt.Fprintf(t.w(), "\tb.hi %s\n", back)
	fmt.Fprintf(t.w(), "%s:\n", fwd)
	fmt.Fprintf(t.w(), "\tldrb w14, [x16], #1\n")
	fmt.Fprintf(t.w(), "\tstrb w14, [x17], #1\n")
	fmt.Fprintf(t.w(), "\tsubs x15, x15, #1\n")
	fmt.Fprintf(t.w(), "\tb.ne %s\n", fwd)
	fmt.Fprintf(t.w(), "\tb %s\n", done)
	fmt.Fprintf(t.w(), "%s:\n", back)
	fmt.Fprintf(t.w(), "\tadd x16, x16, x15\n")
	fmt.Fprintf(t.w(), "\tsub x16, x16, #1\n")
	fmt.Fprintf(t.w(), "\tadd x17, x17, x15\n")
	fmt.Fprintf(t.w(), "\tsub x17, x17, #1\n")
	fmt.Fprintf(t.w(), "%s:\n", backLoop)
	fmt.Fprintf(t.w(), "\tldrb w14, [x16], #-1\n")
	fmt.Fprintf(t.w(), "\tstrb w14, [x17], #-1\n")
	fmt.Fprintf(t.w(), "\tsubs x15, x15, #1\n")
	fmt.Fprintf(t.w(), "\tb.ne %s\n", backLoop)
	fmt.Fprintf(t.w(), "%s:\n", done)
}

// emitTlsAddr loads a thread-local address using the target object format.
func (t *ARM64Target) emitTlsAddr(ins ir.Instruction, f *ir.Function) {
	if t.Apple {
		t.emitMachOTlsAddr(ins, f)
		return
	}
	t.emitELFTlsAddr(ins, f)
}

// emitAlloc handles a dynamic-sized alloc. Constant allocs are normally
// converted to frame slots by lowerAllocs before reaching this function.
// Dynamic allocation rounds the size to 16 bytes, subtracts it from SP, and
// returns the new SP. The function epilogue resets SP from x29.
func (t *ARM64Target) emitAlloc(ins ir.Instruction, size int, f *ir.Function) {
	// Constant allocations are turned into frame slots by lowerAllocs.
	// Dynamic sizes adjust SP; round to 16 bytes to keep the stack aligned.
	dst := t.formatRef(ins.To, ir.Kl, f)
	if ins.Arg[0].Kind == ir.RCon || ins.Arg[0].Kind == ir.RInt {
		val := uint64(ins.Arg[0].Val)
		if ins.Arg[0].Kind == ir.RCon {
			val = f.Constants[ins.Arg[0].Val].Val
		}
		t.emitMoveImm("x16", val, true)
	} else {
		src := t.formatRef(ins.Arg[0], ir.Kl, f)
		if src != "x16" {
			fmt.Fprintf(t.w(), "\tmov x16, %s\n", src)
		}
	}
	fmt.Fprintf(t.w(), "\tadd x16, x16, #15\n")
	fmt.Fprintf(t.w(), "\tand x16, x16, #-16\n")
	fmt.Fprintf(t.w(), "\tsub sp, sp, x16\n")
	if dst != "sp" {
		fmt.Fprintf(t.w(), "\tmov %s, sp\n", dst)
	}
}
