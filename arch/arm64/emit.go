package arm64

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/ir"
)

// symPrefix returns the global symbol prefix. Mach-O symbols start with an
// extra underscore; ELF symbols do not.
func (t *ARM64Target) symPrefix() string {
	if t.Apple {
		return "_"
	}
	return ""
}

// emitELFStackNote marks the ELF stack as non-executable. GNU ld warns when
// this note is missing, and some hardened toolchains reject such objects.
func (t *ARM64Target) emitELFStackNote() {
	if t.Apple || t.stackNoteEmitted {
		return
	}
	fmt.Fprintf(t.w(), ".section .note.GNU-stack,\"\",%%progbits\n")
	t.stackNoteEmitted = true
}

// Emit writes one function as assembly.
//
// The layout is:
//
//	.text
//	optional .globl
//	function label
//	prologue (save x29/x30 and callee-saved registers)
//	frame allocation
//	one label + instruction list per block
//	terminator for each block
//
// Emit returns the first unsupported-opcode error instead of silently writing
// an instruction that the CPU cannot execute.
func (t *ARM64Target) Emit(f *ir.Function, globals []string) error {
	t.err = nil
	pfx := t.symPrefix()
	t.emitELFStackNote()
	if t.Debug && !t.fileEmitted && t.SourceFile != "" {
		fmt.Fprintf(t.w(), ".file 1 %q\n", t.SourceFile)
		t.fileEmitted = true
	}
	fmt.Fprintf(t.w(), ".text\n")
	if f.Exported {
		fmt.Fprintf(t.w(), ".globl %s%s\n", pfx, f.Name)
	}
	if !t.Apple {
		fmt.Fprintf(t.w(), ".type %s%s, %%function\n", pfx, f.Name)
	}
	fmt.Fprintf(t.w(), ".p2align 2\n")
	fmt.Fprintf(t.w(), "%s%s:\n", pfx, f.Name)

	prologueSize := t.prologueSize(f)
	fmt.Fprintf(t.w(), "\tstp x29, x30, [sp, #-%d]!\n", prologueSize)
	for i, reg := range f.CalleeSaved {
		fmt.Fprintf(t.w(), "\tstr %s, [sp, #%d]\n", t.reg64Name(reg), 16+i*8)
	}
	fmt.Fprintf(t.w(), "\tmov x29, sp\n")

	frameSize := t.calculateFrame(f)
	if frameSize > 0 {
		t.emitFrameAlloc(frameSize)
	}

	t.CurrentGlobals = globals

	for i, b := range f.Blocks {
		lblPrefix := ".L"
		if t.Apple {
			lblPrefix = "L"
		}
		fmt.Fprintf(t.w(), "%s%s_%d:\t// @%s\n", lblPrefix, f.Name, b.Id, b.Name)

		t.PendingCmp = nil
		for _, ins := range b.Ins {
			if t.Debug && t.fileEmitted && ins.Line != 0 {
				fmt.Fprintf(t.w(), "\t.loc 1 %d 0\n", ins.Line)
			}
			t.emitIns(ins, f)
		}
		var next *ir.Block
		if i+1 < len(f.Blocks) {
			next = f.Blocks[i+1]
		}
		t.emitJump(b, f, next)
	}
	if !t.Apple {
		fmt.Fprintf(t.w(), ".size %s%s, .-%s%s\n", pfx, f.Name, pfx, f.Name)
	}
	return t.err
}

// calleeSaveAreaSize rounds the save area up to 16 bytes so SP stays aligned.
func (t *ARM64Target) calleeSaveAreaSize(f *ir.Function) int {
	n := len(f.CalleeSaved) * 8
	return (n + 15) &^ 15
}

// prologueSize is the distance from the entry SP to x29:
// 16 bytes for x29/x30 plus the rounded callee-save area.
func (t *ARM64Target) prologueSize(f *ir.Function) int {
	return 16 + t.calleeSaveAreaSize(f)
}

// calculateFrame returns the stack bytes needed below x29. Spill slots and
// alloc blocks share this frame; FrameSize is maintained by the spill pass and
// ABI lowering.
func (t *ARM64Target) calculateFrame(f *ir.Function) int {
	maxSlot := -1
	for _, tmp := range f.Temps {
		if tmp.Slot > maxSlot {
			maxSlot = tmp.Slot
		}
	}
	spillSize := 0
	if maxSlot >= 0 {
		spillSize = (maxSlot + 1) * 8
	}
	if f.FrameSize > spillSize {
		return f.FrameSize
	}
	return spillSize
}

// emitFrameAlloc subtracts the frame size from SP. It rounds to 16 bytes and
// uses a scratch register for sizes that do not fit in an add immediate.
func (t *ARM64Target) emitFrameAlloc(size int) {
	size = (size + 15) &^ 15
	if size <= 4095 {
		fmt.Fprintf(t.w(), "\tsub sp, sp, #%d\n", size)
	} else {
		fmt.Fprintf(t.w(), "\tmov x16, #%d\n", size&0xffff)
		if size > 0xffff {
			fmt.Fprintf(t.w(), "\tmovk x16, #%d, lsl #16\n", (size>>16)&0xffff)
		}
		fmt.Fprintf(t.w(), "\tsub sp, sp, x16\n")
	}
}

// reg64Name returns the 64-bit name of a physical register. Both GPRs
// (x0..x30) and FPRs (d0..d31) are used in callee-save slots.
func (t *ARM64Target) reg64Name(reg int) string {
	if reg >= V0 && reg < V0+32 {
		return fmt.Sprintf("d%d", reg-V0)
	}
	if reg >= 0 && reg < len(gprNames) {
		return gprNames[reg]
	}
	return fmt.Sprintf("r%d", reg)
}

// emitJump writes the block terminator.
//
// If a delayed comparison matches the conditional jump, the compare sets
// flags and a conditional branch replaces the materialized 0/1 value. All
// other compares are flushed first so their result is available.
func (t *ARM64Target) emitJump(b *ir.Block, f *ir.Function, next *ir.Block) {
	lblPrefix := ".L"
	if t.Apple {
		lblPrefix = "L"
	}

	if b.Jmp.Type == ir.Jjnz && t.PendingCmp != nil && t.PendingCmp.To == b.Jmp.Arg {
		// Branch fusion: cmp + b.cond. When one arm is the following block,
		// invert the condition and leave the other arm as the fallthrough.
		t.emitCmpOnly(*t.PendingCmp, f)
		cond := swappedCmpCond(t.cmpCond(t.PendingCmp.Op), *t.PendingCmp)
		switch {
		case b.S2 == next:
			fmt.Fprintf(t.w(), "\tb.%s %s%s_%d\n", cond, lblPrefix, f.Name, b.S1.Id)
		case b.S1 == next:
			fmt.Fprintf(t.w(), "\tb.%s %s%s_%d\n", invertCond(cond), lblPrefix, f.Name, b.S2.Id)
		default:
			fmt.Fprintf(t.w(), "\tb.%s %s%s_%d\n", cond, lblPrefix, f.Name, b.S1.Id)
			fmt.Fprintf(t.w(), "\tb %s%s_%d\n", lblPrefix, f.Name, b.S2.Id)
		}
		t.PendingCmp = nil
		return
	}

	t.flushPendingCmp(f)

	switch b.Jmp.Type {
	case ir.Jret, ir.Jretw, ir.Jretl, ir.Jrets, ir.Jretd:
		if b.Jmp.Type != ir.Jret {
			cls := b.Jmp.Type.Class()
			dst := ir.PhysicalReg(X0)
			if cls.IsFloat() {
				dst = ir.PhysicalReg(V0)
			}
			if !b.Jmp.Arg.IsUndef() {
				val := t.formatRef(b.Jmp.Arg, cls, f)
				dstReg := t.formatRef(dst, cls, f)
				if dstReg != val {
					if cls.IsFloat() {
						fmt.Fprintf(t.w(), "\tfmov %s, %s\n", dstReg, val)
					} else {
						fmt.Fprintf(t.w(), "\tmov %s, %s\n", dstReg, val)
					}
				}
			}
		}
		t.emitEpilogue(f)
	case ir.Jjmp:
		if b.S1 != nil {
			if b.S1 != next {
				fmt.Fprintf(t.w(), "\tb %s%s_%d\n", lblPrefix, f.Name, b.S1.Id)
			}
		} else {
			t.emitEpilogue(f)
		}
	case ir.Jjnz:
		if b.Jmp.Arg.Kind == ir.RCon || b.Jmp.Arg.Kind == ir.RInt {
			val := uint64(b.Jmp.Arg.Val)
			if b.Jmp.Arg.Kind == ir.RCon {
				val = f.Constants[b.Jmp.Arg.Val].Val
			}
			target := b.S1
			if val == 0 {
				target = b.S2
			}
			if target != next {
				fmt.Fprintf(t.w(), "\tb %s%s_%d\n", lblPrefix, f.Name, target.Id)
			}
			return
		}
		switch {
		case b.S1 == next:
			fmt.Fprintf(t.w(), "\tcbz %s, %s%s_%d\n", t.formatRef(b.Jmp.Arg, ir.Kl, f), lblPrefix, f.Name, b.S2.Id)
		case b.S2 == next:
			fmt.Fprintf(t.w(), "\tcbnz %s, %s%s_%d\n", t.formatRef(b.Jmp.Arg, ir.Kl, f), lblPrefix, f.Name, b.S1.Id)
		default:
			fmt.Fprintf(t.w(), "\tcbnz %s, %s%s_%d\n", t.formatRef(b.Jmp.Arg, ir.Kl, f), lblPrefix, f.Name, b.S1.Id)
			fmt.Fprintf(t.w(), "\tb %s%s_%d\n", lblPrefix, f.Name, b.S2.Id)
		}
	}
}

func invertCond(cond string) string {
	switch cond {
	case "eq":
		return "ne"
	case "ne":
		return "eq"
	case "lt":
		return "ge"
	case "ge":
		return "lt"
	case "le":
		return "gt"
	case "gt":
		return "le"
	case "lo":
		return "hs"
	case "hs":
		return "lo"
	case "ls":
		return "hi"
	case "hi":
		return "ls"
	case "mi":
		return "pl"
	case "pl":
		return "mi"
	case "vc":
		return "vs"
	case "vs":
		return "vc"
	default:
		return cond
	}
}

// emitEpilogue restores SP, callee-saved registers, x29/x30, and returns.
// All return instructions jump here; there is one exit sequence per return
// site in the generated code.
func (t *ARM64Target) emitEpilogue(f *ir.Function) {
	prologueSize := t.prologueSize(f)
	fmt.Fprintf(t.w(), "\tmov sp, x29\n")
	for i, reg := range f.CalleeSaved {
		fmt.Fprintf(t.w(), "\tldr %s, [sp, #%d]\n", t.reg64Name(reg), 16+i*8)
	}
	fmt.Fprintf(t.w(), "\tldp x29, x30, [sp], #%d\n", prologueSize)
	fmt.Fprintf(t.w(), "\tret\n")
}

// flushPendingCmp materializes a delayed comparison as a normal cset result.
func (t *ARM64Target) flushPendingCmp(f *ir.Function) {
	if t.PendingCmp != nil {
		ins := *t.PendingCmp
		t.PendingCmp = nil
		t.emitInsDirect(ins, f)
	}
}

// isComparison reports whether the opcode produces a condition flag result.
func isComparison(op ir.Opcode) bool {
	switch op {
	case ir.Oceqw, ir.Ocnew, ir.Ocsltw, ir.Ocslew, ir.Ocsgtw, ir.Ocsgew,
		ir.Ocugew, ir.Ocugtw, ir.Oculew, ir.Ocultw,
		ir.Oceql, ir.Ocnel, ir.Ocsltl, ir.Ocslel, ir.Ocsgtl, ir.Ocsgel,
		ir.Ocugel, ir.Ocugtl, ir.Oculel, ir.Ocultl,
		ir.Oceqs, ir.Ocnes, ir.Oclts, ir.Ocles, ir.Ocgts, ir.Ocges, ir.Ocos, ir.Ocuos,
		ir.Oceqd, ir.Ocned, ir.Ocltd, ir.Ocled, ir.Ocgtd, ir.Ocged, ir.Ocod, ir.Ocuod:
		return true
	}
	return false
}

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
		src := t.formatRef(ins.Arg[0], ir.Ks, f)
		fmt.Fprintf(t.w(), "\tfcvt %s, %s\n", dst, src)
	case ir.Otruncd:
		dst := t.formatRef(ins.To, ir.Ks, f)
		src := t.formatRef(ins.Arg[0], ir.Kd, f)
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
	src := t.formatRef(ins.Arg[0], ir.Kw, f)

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
			fmt.Fprintf(t.w(), "\tfmov %s, %s\n",
				t.formatRef(ins.To, ir.Ks, f), t.formatRef(srcRef, ir.Kw, f))
		} else {
			fmt.Fprintf(t.w(), "\tfmov %s, %s\n",
				t.formatRef(ins.To, ir.Kd, f), t.formatRef(srcRef, ir.Kl, f))
		}
	case !dstFPR && srcFPR:
		if ins.Cls == ir.Kw {
			fmt.Fprintf(t.w(), "\tfmov %s, %s\n",
				t.formatRef(ins.To, ir.Kw, f), t.formatRef(srcRef, ir.Ks, f))
		} else {
			fmt.Fprintf(t.w(), "\tfmov %s, %s\n",
				t.formatRef(ins.To, ir.Kl, f), t.formatRef(srcRef, ir.Kd, f))
		}
	default:
		dst := t.formatRef(ins.To, ins.Cls, f)
		src := t.formatRef(srcRef, ins.Cls, f)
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
	fmt.Fprintf(t.w(), "\t%s %s, %s\n",
		cmd, t.formatRef(ins.To, ins.Cls, f), t.formatRef(ins.Arg[0], srcCls, f))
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
	fmt.Fprintf(t.w(), "\t%s %s, %s\n",
		cmd, t.formatRef(ins.To, ins.Cls, f), t.formatRef(ins.Arg[0], srcCls, f))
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

// emitTlsAddr loads the address of a thread-local symbol.
//
// Mach-O TLS uses a descriptor:
//
//	adrp x0, sym@TLVPPAGE
//	ldr  x0, [x0, sym@TLVPPAGEOFF]  // descriptor address
//	ldr  x8, [x0]                   // __tlv_bootstrap
//	blr  x8                        // returns this thread's address
//
// The bootstrap call clobbers caller-saved registers. Spill marks live
// values across Otlsaddr so this sequence is safe.
func (t *ARM64Target) emitTlsAddr(ins ir.Instruction, f *ir.Function) {
	sym := t.formatRef(ins.Arg[0], ir.Kl, f)
	dst := t.formatRef(ins.To, ir.Kl, f)
	if !t.Apple {
		// ELF initial-exec TLS. The GOT holds the module-relative offset;
		// adding the thread pointer yields this thread's address.
		fmt.Fprintf(t.w(), "\tadrp x0, :gottprel:%s\n", sym)
		fmt.Fprintf(t.w(), "\tldr x0, [x0, :gottprel_lo12:%s]\n", sym)
		fmt.Fprintf(t.w(), "\tmrs x1, tpidr_el0\n")
		fmt.Fprintf(t.w(), "\tadd x0, x1, x0\n")
		if dst != "x0" {
			fmt.Fprintf(t.w(), "\tmov %s, x0\n", dst)
		}
		return
	}
	fmt.Fprintf(t.w(), "\tadrp x0, %s@TLVPPAGE\n", sym)
	fmt.Fprintf(t.w(), "\tldr x0, [x0, %s@TLVPPAGEOFF]\n", sym)
	fmt.Fprintf(t.w(), "\tldr x8, [x0]\n")
	fmt.Fprintf(t.w(), "\tblr x8\n")
	if dst != "x0" {
		fmt.Fprintf(t.w(), "\tmov %s, x0\n", dst)
	}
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

// emitCmpOnly sets flags without producing a 0/1 value. It is used by branch
// fusion immediately before b.cond.
func (t *ARM64Target) emitCmpOnly(ins ir.Instruction, f *ir.Function) {
	if ins.Cls.IsFloat() {
		src1 := t.floatOperand(ins.Arg[0], ins.Cls, f, scratchFPR0)
		src2 := t.floatOperand(ins.Arg[1], ins.Cls, f, scratchFPR1)
		fmt.Fprintf(t.w(), "\tfcmp %s, %s\n", src1, src2)
	} else {
		src1, src2 := t.cmpOperands(ins, f)
		fmt.Fprintf(t.w(), "\tcmp %s, %s\n", src1, src2)
	}
}

// cmpCond maps a comparison opcode to an ARM64 condition code.
// Examples: signed less-than -> lt, unsigned greater-than -> hi, ordered
// float compare -> vc (no overflow/NaN), unordered -> vs.
func (t *ARM64Target) cmpCond(op ir.Opcode) string {
	switch op {
	case ir.Oceqw, ir.Oceql, ir.Oceqs, ir.Oceqd:
		return "eq"
	case ir.Ocnew, ir.Ocnel, ir.Ocnes, ir.Ocned:
		return "ne"
	case ir.Ocsltw, ir.Ocsltl:
		return "lt"
	case ir.Ocslew, ir.Ocslel:
		return "le"
	case ir.Oclts, ir.Ocltd:
		return "mi"
	case ir.Ocles, ir.Ocled:
		return "ls"
	case ir.Ocsgtw, ir.Ocsgtl, ir.Ocgts, ir.Ocgtd:
		return "gt"
	case ir.Ocsgew, ir.Ocsgel, ir.Ocges, ir.Ocged:
		return "ge"
	case ir.Ocultw, ir.Ocultl:
		return "lo"
	case ir.Oculew, ir.Oculel:
		return "ls"
	case ir.Ocugtw, ir.Ocugtl:
		return "hi"
	case ir.Ocugew, ir.Ocugel:
		return "hs"
	case ir.Ocos, ir.Ocod:
		return "vc"
	case ir.Ocuos, ir.Ocuod:
		return "vs"
	default:
		return "al"
	}
}

// emitMem writes a load/store with the correct ARM64 addressing mode.
//
// Address forms:
//
//	RArg   -> [x29 + prologueSize + offset]  (incoming stack argument)
//	RFrame -> [x29 - distance]               (frame blob/alloc)
//	RSlot  -> [x29 - (slot+1)*8]             (spill slot)
//	RSym   -> materialize symbol address, then [x16]
//	RCon/RInt -> materialize constant address, then [xN]
//	RReg   -> [xN]
//
// Small offsets use the instruction's immediate field. Large offsets are
// materialized into x16 first. This also handles the limited negative range
// of unscaled ldr/str.
func (t *ARM64Target) emitMem(cmd string, r string, addr ir.Ref, off int32, cls ir.Class, f *ir.Function) {
	switch addr.Kind {
	case ir.RArg:
		// Incoming stack arguments start right above the caller's SP.
		// x29 points below the saved frame, so add the prologue size.
		o := t.prologueSize(f) + int(addr.Val) + int(off)
		t.emitMemBase(cmd, r, "x29", o, cls, f)
		return
	case ir.RFrame:
		// Frame addresses are x29 - distance. A folded offset just changes
		// the distance to the same location.
		o := -int(addr.Val) + int(off)
		t.emitMemX29(cmd, r, o, cls)
		return
	case ir.RSlot:
		// Spill slots live below x29 inside the allocated frame.
		o := -(int(addr.Val)+1)*8 + int(off)
		t.emitMemX29(cmd, r, o, cls)
		return
	case ir.RSym:
		t.emitSymAddr("x16", t.formatRef(addr, ir.Kl, f))
		if off != 0 {
			t.emitAddImm("x16", "x16", int(off))
		}
		fmt.Fprintf(t.w(), "\t%s %s, [x16]\n", cmd, r)
		return
	case ir.RCon, ir.RInt:
		addrReg := t.intOperand(addr, ir.Kl, f, scratchGPR0)
		if off != 0 {
			if addrReg != "x16" {
				t.emitAddImm("x16", addrReg, int(off))
			} else {
				t.emitAddImm("x16", "x16", int(off))
			}
			addrReg = "x16"
		}
		fmt.Fprintf(t.w(), "\t%s %s, [%s]\n", cmd, r, addrReg)
		return
	default:
		base := t.formatRef(addr, ir.Kl, f)
		t.emitMemBase(cmd, r, base, int(off), cls, f)
	}
}

// emitMemX29 handles frame/spill addresses. The assembler accepts small
// signed x29 offsets; larger distances are materialized in x16.
func (t *ARM64Target) emitMemX29(cmd, r string, off int, cls ir.Class) {
	if off >= -256 && off <= 255 {
		fmt.Fprintf(t.w(), "\t%s %s, [x29, #%d]\n", cmd, r, off)
		return
	}
	_ = cls
	t.emitAddImm("x16", "x29", off)
	fmt.Fprintf(t.w(), "\t%s %s, [x16]\n", cmd, r)
}

// emitMemBase emits a load/store relative to base plus off.
// If the offset cannot be encoded in the instruction, it is materialized
// through the reserved x16 scratch register.
func (t *ARM64Target) emitMemBase(cmd, r, base string, off int, cls ir.Class, f *ir.Function) {
	if off == 0 {
		fmt.Fprintf(t.w(), "\t%s %s, [%s]\n", cmd, r, base)
		return
	}
	if memOffsetFits(cmd, off, cls) {
		fmt.Fprintf(t.w(), "\t%s %s, [%s, #%d]\n", cmd, r, base, off)
		return
	}
	// Negative or too-large offsets: compute the final address in x16.
	t.emitAddImm("x16", base, off)
	fmt.Fprintf(t.w(), "\t%s %s, [x16]\n", cmd, r)
}

// emitAddImm emits add/sub dst, base, immediate. A non-encodable immediate is
// loaded into x17 first, so x16 remains available as the destination.
func (t *ARM64Target) emitAddImm(dst, base string, imm int) {
	if imm >= 0 && imm <= 4095 {
		fmt.Fprintf(t.w(), "\tadd %s, %s, #%d\n", dst, base, imm)
		return
	}
	if imm < 0 && -imm <= 4095 {
		fmt.Fprintf(t.w(), "\tsub %s, %s, #%d\n", dst, base, -imm)
		return
	}
	scratch := "x17"
	if dst == "x17" {
		scratch = "x16"
	}
	t.emitMoveImm(scratch, uint64(int64(imm)), true)
	fmt.Fprintf(t.w(), "\tadd %s, %s, %s\n", dst, base, scratch)
}

// memOffsetFits reports whether ARM64 can encode base+off directly for this
// instruction. Loads/stores use a scaled unsigned immediate; negative offsets
// go through the generic address path.
func memOffsetFits(cmd string, off int, cls ir.Class) bool {
	if off < 0 || off > 4095 {
		return false
	}
	scale := 1
	switch cmd {
	case "ldrb", "strb", "ldrsb":
		scale = 1
	case "ldrh", "strh", "ldrsh":
		scale = 2
	case "ldrsw":
		scale = 4
	default:
		if cls == ir.Kw || cls == ir.Ks {
			scale = 4
		} else {
			scale = 8
		}
	}
	return off%scale == 0
}

// emitSymAddr materializes the address of a global symbol.
// Apple uses @PAGE/@PAGEOFF; ELF uses :lo12:.
func (t *ARM64Target) emitSymAddr(reg, sym string) {
	if t.Apple {
		fmt.Fprintf(t.w(), "\tadrp %s, %s@PAGE\n", reg, sym)
		fmt.Fprintf(t.w(), "\tadd %s, %s, %s@PAGEOFF\n", reg, reg, sym)
	} else {
		fmt.Fprintf(t.w(), "\tadrp %s, %s\n", reg, sym)
		fmt.Fprintf(t.w(), "\tadd %s, %s, :lo12:%s\n", reg, reg, sym)
	}
}

// formatRef turns a Ref into an assembly spelling for the given class.
// It handles GPR/FPR naming, constants, spill/frame addresses, and Apple
// symbol prefixes.
func (t *ARM64Target) formatRef(r ir.Ref, cls ir.Class, f *ir.Function) string {
	switch r.Kind {
	case ir.RReg:
		if r.Val == SP {
			return "sp"
		}
		if r.Val >= V0 && r.Val < V0+32 {
			n := r.Val - V0
			if cls == ir.Ks {
				return fmt.Sprintf("s%d", n)
			}
			return fmt.Sprintf("d%d", n)
		}
		if r.Val < uint32(len(gpr32Names)) {
			if cls == ir.Kw || cls == ir.Kb || cls == ir.Kh {
				return gpr32Names[r.Val]
			}
			return gprNames[r.Val]
		}
		return fmt.Sprintf("r%d", r.Val)
	case ir.RCon:
		return fmt.Sprintf("#%d", f.Constants[r.Val].Val)
	case ir.RInt:
		return fmt.Sprintf("#%d", int32(r.Val))
	case ir.RSlot:
		return fmt.Sprintf("[x29, #%d]", -(int(r.Val)+1)*8)
	case ir.RSym:
		idx := int(r.Val)
		name := fmt.Sprintf("sym_%d", r.Val)
		if idx < len(t.CurrentGlobals) {
			name = t.CurrentGlobals[idx]
		}
		return t.symPrefix() + name
	default:
		return fmt.Sprintf("VREG_%d", r.Val)
	}
}

// EmitData writes one global object.
//
// Normal data goes to .data. Thread-local data on Apple needs two parts:
//
//	__DATA,__thread_data  -> the initial value, labeled sym$tlv$init
//	__DATA,__thread_vars  -> a descriptor { __tlv_bootstrap, 0, init }
//
// The descriptor is what @TLVPPAGE resolves when code takes the address of a
// thread variable.
func (t *ARM64Target) EmitData(d *ir.Data) {
	pfx := t.symPrefix()
	t.emitELFStackNote()

	if d.Thread {
		if t.Apple {
			fmt.Fprintf(t.w(), ".section __DATA,__thread_vars,thread_local_variables\n")
			fmt.Fprintf(t.w(), ".globl %s%s\n", pfx, d.Label)
			fmt.Fprintf(t.w(), "%s%s:\n", pfx, d.Label)
			fmt.Fprintf(t.w(), "\t.quad __tlv_bootstrap\n")
			fmt.Fprintf(t.w(), "\t.quad 0\n")
			fmt.Fprintf(t.w(), "\t.quad %s%s$tlv$init\n", pfx, d.Label)
			fmt.Fprintf(t.w(), ".section __DATA,__thread_data,thread_local_regular\n")
			fmt.Fprintf(t.w(), ".p2align 3\n")
			fmt.Fprintf(t.w(), "%s%s$tlv$init:\n", pfx, d.Label)
			t.emitDataItems(d.Items, pfx)
			return
		}

		fmt.Fprintf(t.w(), ".section .tdata,\"awT\",%%progbits\n")
		if d.Exported {
			fmt.Fprintf(t.w(), ".globl %s%s\n", pfx, d.Label)
		}
		fmt.Fprintf(t.w(), ".type %s%s, %%tls_object\n", pfx, d.Label)
		fmt.Fprintf(t.w(), ".p2align 3\n")
		fmt.Fprintf(t.w(), "%s%s:\n", pfx, d.Label)
		t.emitDataItems(d.Items, pfx)
		fmt.Fprintf(t.w(), ".size %s%s, .-%s%s\n", pfx, d.Label, pfx, d.Label)
		return
	}

	fmt.Fprintf(t.w(), ".data\n")
	if d.Exported {
		fmt.Fprintf(t.w(), ".globl %s%s\n", pfx, d.Label)
	}
	if !t.Apple {
		fmt.Fprintf(t.w(), ".type %s%s, %%object\n", pfx, d.Label)
	}
	fmt.Fprintf(t.w(), ".p2align 3\n")
	fmt.Fprintf(t.w(), "%s%s:\n", pfx, d.Label)
	t.emitDataItems(d.Items, pfx)
	if !t.Apple {
		fmt.Fprintf(t.w(), ".size %s%s, .-%s%s\n", pfx, d.Label, pfx, d.Label)
	}
}

// emitDataItems writes the individual bytes/words/strings of a data object.
// For "b" string items, .ascii is used: QBE strings are raw bytes, and an
// explicit "b 0" is used when a terminator is wanted.
func (t *ARM64Target) emitDataItems(items []ir.DataItem, pfx string) {
	for _, item := range items {
		switch item.Type {
		case "b":
			if item.Label != "" {
				fmt.Fprintf(t.w(), "\t.byte %s%s\n", pfx, item.Label)
			} else if item.String != "" {
				// QBE string data items are raw bytes; explicit zero
				// bytes are used to terminate strings.
				fmt.Fprintf(t.w(), "\t.ascii %q\n", item.String)
			} else {
				fmt.Fprintf(t.w(), "\t.byte %d\n", item.Value)
			}
		case "h":
			if item.Label != "" {
				fmt.Fprintf(t.w(), "\t.hword %s%s\n", pfx, item.Label)
			} else {
				fmt.Fprintf(t.w(), "\t.hword %d\n", item.Value)
			}
		case "w":
			if item.Label != "" {
				fmt.Fprintf(t.w(), "\t.word %s%s\n", pfx, item.Label)
			} else {
				fmt.Fprintf(t.w(), "\t.word %d\n", item.Value)
			}
		case "l":
			if item.Label != "" {
				fmt.Fprintf(t.w(), "\t.quad %s%s\n", pfx, item.Label)
			} else {
				fmt.Fprintf(t.w(), "\t.quad %d\n", item.Value)
			}
		case "s":
			if item.Label != "" {
				fmt.Fprintf(t.w(), "\t.word %s%s\n", pfx, item.Label)
			} else {
				fmt.Fprintf(t.w(), "\t.word %d\n", uint32(item.Value))
			}
		case "d":
			if item.Label != "" {
				fmt.Fprintf(t.w(), "\t.quad %s%s\n", pfx, item.Label)
			} else {
				fmt.Fprintf(t.w(), "\t.quad %d\n", uint64(item.Value))
			}
		case "z":
			fmt.Fprintf(t.w(), "\t.zero %d\n", item.Value)
		}
	}
}
