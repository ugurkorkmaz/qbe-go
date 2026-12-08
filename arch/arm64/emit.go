package arm64

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/internal/asmfmt"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// emitPlatformPreamble writes any object-format preamble required before the
// first section. Mach-O needs none; ELF marks the stack non-executable.
func (t *ARM64Target) emitPlatformPreamble() {
	if !t.Apple {
		t.emitELFStackNote()
	}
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
// Emit writes one function as Mach-O or ELF assembly. globals maps RSym
// indexes to symbol names.
func (t *ARM64Target) Emit(f *ir.Function, globals []string) error {
	t.err = nil
	pfx := t.symPrefix()
	t.markSymbol(f.Name, f.Exported)
	t.emitDebugFiles(f)
	t.emitELFStackNote()
	if !t.Apple && f.Section != "" {
		fmt.Fprintln(t.w(), asmfmt.ELFSection(f.Section, f.SectionFlags))
	} else {
		fmt.Fprintf(t.w(), ".text\n")
	}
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
		fmt.Fprintf(t.w(), "\tstr %s, [sp, #%d]\n", t.RegName(reg), 16+i*8)
	}
	fmt.Fprintf(t.w(), "\tmov x29, sp\n")

	frameSize := t.calculateFrame(f)
	if frameSize > 0 {
		t.emitFrameAlloc(frameSize)
	}

	t.currentGlobals = globals

	for i, b := range f.Blocks {
		fmt.Fprintf(t.w(), "%s%s_%d:\t// @%s\n", t.labelPrefix(), f.Name, b.Id, b.Name)

		t.pendingCmp = nil
		for _, ins := range b.Ins {
			t.emitInstructionDebug(f, ins)
			t.emitIns(ins, f)
		}
		var next *ir.Block
		if i+1 < len(f.Blocks) {
			next = f.Blocks[i+1]
		}
		t.emitJumpDebug(f, b.Jmp)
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

	if b.Jmp.Type == ir.Jjnz && t.pendingCmp != nil && t.pendingCmp.To == b.Jmp.Arg {
		// Branch fusion: cmp + b.cond. When one arm is the following block,
		// invert the condition and leave the other arm as the fallthrough.
		t.emitCmpOnly(*t.pendingCmp, f)
		cond := swappedCmpCond(t.cmpCond(t.pendingCmp.Op), *t.pendingCmp)
		switch {
		case b.S2 == next:
			fmt.Fprintf(t.w(), "\tb.%s %s%s_%d\n", cond, lblPrefix, f.Name, b.S1.Id)
		case b.S1 == next:
			fmt.Fprintf(t.w(), "\tb.%s %s%s_%d\n", invertCond(cond), lblPrefix, f.Name, b.S2.Id)
		default:
			fmt.Fprintf(t.w(), "\tb.%s %s%s_%d\n", cond, lblPrefix, f.Name, b.S1.Id)
			fmt.Fprintf(t.w(), "\tb %s%s_%d\n", lblPrefix, f.Name, b.S2.Id)
		}
		t.pendingCmp = nil
		return
	}

	t.flushpendingCmp(f)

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
	case ir.Jhlt:
		fmt.Fprintf(t.w(), "\tbrk #1000\n")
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
		fmt.Fprintf(t.w(), "\tldr %s, [sp, #%d]\n", t.RegName(reg), 16+i*8)
	}
	fmt.Fprintf(t.w(), "\tldp x29, x30, [sp], #%d\n", prologueSize)
	fmt.Fprintf(t.w(), "\tret\n")
}

// flushpendingCmp materializes a delayed comparison as a normal cset result.
func (t *ARM64Target) flushpendingCmp(f *ir.Function) {
	if t.pendingCmp != nil {
		ins := *t.pendingCmp
		t.pendingCmp = nil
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

// emitSymAddr materializes a global symbol address. Local symbols use direct
// page relocations; exported or external symbols go through the GOT so the
// result is valid in PIE executables and shared libraries.
func (t *ARM64Target) emitSymAddr(reg, sym string) {
	got := t.symbolNeedsGOT(sym)
	if t.Apple {
		t.emitMachOSymAddr(reg, sym, got)
		return
	}
	t.emitELFSymAddr(reg, sym, got)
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
		if idx < len(t.currentGlobals) {
			name = t.currentGlobals[idx]
		}
		return t.symPrefix() + name
	default:
		return fmt.Sprintf("VREG_%d", r.Val)
	}
}

// EmitData writes one global object using the target object format.
// EmitData writes one global data object using the selected object format.
func (t *ARM64Target) EmitData(d *ir.Data) {
	t.markSymbol(d.Label, d.Exported || d.Common)
	t.emitPlatformPreamble()
	if t.Apple {
		t.emitMachOData(d)
		return
	}
	t.emitELFData(d)
}

// dataLabel formats a symbol reference with an optional byte offset.
func dataLabel(pfx string, item ir.DataItem) string {
	label := pfx + item.Label
	if item.Value != 0 {
		label += fmt.Sprintf("%+d", item.Value)
	}
	return label
}

// emitDataItems writes the individual bytes/words/strings of a data object.
// For "b" string items, .ascii is used: QBE strings are raw bytes, and an
// explicit "b 0" is used when a terminator is wanted.
func (t *ARM64Target) emitDataItems(items []ir.DataItem, pfx string) {
	for _, item := range items {
		switch item.Type {
		case "b":
			if item.Label != "" {
				fmt.Fprintf(t.w(), "\t.byte %s\n", dataLabel(pfx, item))
			} else if item.IsString || item.String != "" {
				// QBE string data items are raw bytes; explicit zero
				// bytes are used to terminate strings.
				fmt.Fprintf(t.w(), "\t.ascii %s\n", asmfmt.QuoteString(item.String))
			} else {
				fmt.Fprintf(t.w(), "\t.byte %d\n", item.Value)
			}
		case "h":
			if item.Label != "" {
				fmt.Fprintf(t.w(), "\t.hword %s\n", dataLabel(pfx, item))
			} else {
				fmt.Fprintf(t.w(), "\t.hword %d\n", item.Value)
			}
		case "w":
			if item.Label != "" {
				fmt.Fprintf(t.w(), "\t.word %s\n", dataLabel(pfx, item))
			} else {
				fmt.Fprintf(t.w(), "\t.word %d\n", item.Value)
			}
		case "l":
			if item.Label != "" {
				fmt.Fprintf(t.w(), "\t.quad %s\n", dataLabel(pfx, item))
			} else {
				fmt.Fprintf(t.w(), "\t.quad %d\n", item.Value)
			}
		case "s":
			if item.Label != "" {
				fmt.Fprintf(t.w(), "\t.word %s\n", dataLabel(pfx, item))
			} else {
				fmt.Fprintf(t.w(), "\t.word %d\n", uint32(item.Value))
			}
		case "d":
			if item.Label != "" {
				fmt.Fprintf(t.w(), "\t.quad %s\n", dataLabel(pfx, item))
			} else {
				fmt.Fprintf(t.w(), "\t.quad %d\n", uint64(item.Value))
			}
		case "z":
			fmt.Fprintf(t.w(), "\t.zero %d\n", item.Value)
		}
	}
}
