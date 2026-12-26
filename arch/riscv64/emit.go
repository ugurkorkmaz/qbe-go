package riscv64

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/internal/asmfmt"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// Emit writes one function as RISC-V ELF RV64IMAFD assembly.
//
// The layout is:
//
// .text
// function label
// prologue (save ra and callee-saved registers)
// one label + instruction list per block
// terminator for each block
//
// Emit returns the first unsupported ABI shape, opcode, or operand instead of
// silently writing an instruction that the CPU cannot execute.
//
// Staged support: only the integer subset needed by the RV64 smoke test is
// emitted (see abi.go and the ops handled by emitIns). Memory access,
// floating point, extensions, and unsigned or other comparisons are reported
// as unsupported.
func (t *RISCV64Target) Emit(f *ir.Function, globals []string) error {
	if err := t.abiErr; err != nil {
		t.abiErr = nil
		return err
	}
	t.err = nil
	t.currentGlobals = globals
	t.markSymbol(f.Name, f.Exported)

	if f.Section != "" {
		fmt.Fprintln(t.w(), asmfmt.ELFSection(f.Section, f.SectionFlags))
	} else {
		fmt.Fprintf(t.w(), ".text\n")
	}
	if f.Exported {
		fmt.Fprintf(t.w(), ".globl %s\n", f.Name)
	}
	fmt.Fprintf(t.w(), ".type %s, @function\n", f.Name)
	fmt.Fprintf(t.w(), "%s:\n", f.Name)

	useFrame := needsFrame(f)
	stackSize := 0
	if useFrame {
		stackSize = frameStackSize(f)
		fmt.Fprintf(t.w(), "\taddi sp, sp, -%d\n", stackSize)
		fmt.Fprintf(t.w(), "\tsd ra, %d(sp)\n", stackSize-8)
		for i, reg := range f.CalleeSaved {
			fmt.Fprintf(t.w(), "\tsd %s, %d(sp)\n", t.RegName(reg), stackSize-8-(i+1)*8)
		}
	}

	// Emit basic blocks
	for i, b := range f.Blocks {
		fmt.Fprintf(t.w(), "%s:\n", blockLabel(f, b))

		for _, ins := range b.Ins {
			t.emitIns(ins, f)
		}

		var next *ir.Block
		if i+1 < len(f.Blocks) {
			next = f.Blocks[i+1]
		}
		if err := t.emitJump(b, f, next, stackSize, useFrame); err != nil {
			return err
		}
	}

	if f.RetPtrSlot != 0 {
		fmt.Fprintf(t.w(), "\t.spill %d\n", f.RetPtrSlot)
	}
	return t.err
}

// frameStackSize returns the 16-byte-aligned frame size. Locals occupy
// [0, FrameSize); the saved ra and callee-saved registers sit above them.
func frameStackSize(f *ir.Function) int {
	saves := 8 * (len(f.CalleeSaved) + 1)
	return (f.FrameSize + saves + 15) &^ 15
}

// emitEpilogue restores ra and callee-saved registers, pops the frame, and
// returns.
func (t *RISCV64Target) emitEpilogue(f *ir.Function, stackSize int, useFrame bool) {
	if useFrame {
		for i := len(f.CalleeSaved) - 1; i >= 0; i-- {
			reg := f.CalleeSaved[i]
			fmt.Fprintf(t.w(), "\tld %s, %d(sp)\n", t.RegName(reg), stackSize-8-(i+1)*8)
		}
		fmt.Fprintf(t.w(), "\tld ra, %d(sp)\n", stackSize-8)
		fmt.Fprintf(t.w(), "\taddi sp, sp, %d\n", stackSize)
	}
	fmt.Fprintf(t.w(), "\tret\n")
}

// blockLabel returns the assembly label for a block. It is unique per
// function and is shared by block definitions and branch targets.
func blockLabel(f *ir.Function, b *ir.Block) string {
	return fmt.Sprintf(".L%s_%d", f.Name, b.Id)
}

// EmitData writes one global data object as RISC-V ELF assembly.
func (t *RISCV64Target) EmitData(d *ir.Data) {
	t.markSymbol(d.Label, d.Exported || d.Common)
	fmt.Fprintf(t.w(), ".data\n")
	fmt.Fprintf(t.w(), "%s:\n", d.Label)
	for _, item := range d.Items {
		switch item.Type {
		case "b":
			if item.IsString {
				fmt.Fprintf(t.w(), "\t.ascii %s\n", item.String)
			} else {
				fmt.Fprintf(t.w(), "\t.byte %d\n", item.Value)
			}
		case "h":
			fmt.Fprintf(t.w(), "\t.hword %d\n", item.Value)
		case "w", "s":
			fmt.Fprintf(t.w(), "\t.word %d\n", item.Value)
		case "l", "d":
			fmt.Fprintf(t.w(), "\t.quad %d\n", item.Value)
		case "z":
			fmt.Fprintf(t.w(), "\t.zero %d\n", item.Value)
		default:
			fmt.Fprintf(t.w(), "\t.space %d\n", item.Value)
		}
	}
}

// emitIns emits one RISC-V instruction.
func (t *RISCV64Target) emitIns(ins ir.Instruction, f *ir.Function) {
	switch ins.Op {
	case ir.Oadd, ir.Osub, ir.Oand, ir.Oor, ir.Oxor, ir.Oshl, ir.Oshr, ir.Osar, ir.Omul, ir.Odiv, ir.Orem:
		t.emitBinary(ins, f)
	case ir.Ocopy:
		t.emitCopy(ins, f)
	case ir.Ocall:
		t.emitCall(ins, f)
	case ir.Oarg, ir.Oargc, ir.Oarge, ir.Oargv, ir.Opar:
		// Consumed by ABI0 before emission.
	case ir.Oceqw, ir.Ocnew, ir.Ocsltw, ir.Ocsgtw:
		t.emitComparison(ins, f)
	default:
		t.unsupported(ins)
	}
}

// emitBinary emits a two-operand integer instruction. Word-class (w)
// operations use the RV64 *W forms so results stay sign-extended from 32
// bits. Immediate operands are materialized into the scratch register, except
// add/sub, which use addi/addiw when the value fits in 12 bits.
func (t *RISCV64Target) emitBinary(ins ir.Instruction, f *ir.Function) {
	var op string
	switch ins.Op {
	case ir.Oadd:
		op = "add"
	case ir.Osub:
		op = "sub"
	case ir.Oand:
		op = "and"
	case ir.Oor:
		op = "or"
	case ir.Oxor:
		op = "xor"
	case ir.Oshl:
		op = "sll"
	case ir.Oshr:
		op = "srl"
	case ir.Osar:
		op = "sra"
	case ir.Omul:
		op = "mul"
	case ir.Odiv:
		op = "div"
	case ir.Orem:
		op = "rem"
	}
	if ins.Cls == ir.Kw && ins.Op != ir.Oand && ins.Op != ir.Oor && ins.Op != ir.Oxor {
		op += "w"
	}

	dst := t.formatRef(ins.To, ins.Cls, f)
	a, b := ins.Arg[0], ins.Arg[1]
	if isImm(a) && isImm(b) {
		t.unsupported(ins)
		return
	}
	if (ins.Op == ir.Oadd || ins.Op == ir.Osub) && isImm(b) && !isImm(a) {
		v := immValue(b, ins.Cls, f)
		if ins.Op == ir.Osub {
			v = -v
		}
		if v >= -2048 && v < 2048 {
			addi := "addi"
			if ins.Cls == ir.Kw {
				addi = "addiw"
			}
			fmt.Fprintf(t.w(), "\t%s %s, %s, %d\n", addi, dst, t.regOperand(a, ins.Cls, f, t.scratch()), v)
			return
		}
	}
	src1 := t.regOperand(a, ins.Cls, f, t.scratch())
	src2 := t.regOperand(b, ins.Cls, f, t.scratch())
	fmt.Fprintf(t.w(), "\t%s %s, %s, %s\n", op, dst, src1, src2)
}

// emitCopy emits a register move or a load of an immediate.
func (t *RISCV64Target) emitCopy(ins ir.Instruction, f *ir.Function) {
	if ins.To.Kind != ir.RReg {
		t.unsupported(ins)
		return
	}
	dst := t.formatRef(ins.To, ins.Cls, f)
	src := ins.Arg[0]
	switch {
	case isImm(src):
		fmt.Fprintf(t.w(), "\tli %s, %d\n", dst, immValue(src, ins.Cls, f))
	case src.Kind == ir.RReg:
		if s := t.formatRef(src, ins.Cls, f); s != dst {
			fmt.Fprintf(t.w(), "\tmv %s, %s\n", dst, s)
		}
	default:
		t.unsupported(ins)
	}
}

// emitCall emits a direct call to a named symbol. The result is taken from
// a0 by an explicit copy that ABI0 inserts after the call.
func (t *RISCV64Target) emitCall(ins ir.Instruction, f *ir.Function) {
	switch ins.Arg[0].Kind {
	case ir.RSym:
		fmt.Fprintf(t.w(), "\tcall %s\n", t.formatRef(ins.Arg[0], ir.Kl, f))
	case ir.RReg:
		fmt.Fprintf(t.w(), "\tjalr ra, 0(%s)\n", t.formatRef(ins.Arg[0], ir.Kl, f))
	default:
		t.unsupported(ins)
	}
}

// emitComparison emits a comparison that produces 0 or 1 in a register.
// Equality uses xor followed by a zero test; ordering uses slt with the
// operands swapped for greater-than.
func (t *RISCV64Target) emitComparison(ins ir.Instruction, f *ir.Function) {
	a, b := ins.Arg[0], ins.Arg[1]
	if isImm(a) && isImm(b) {
		t.unsupported(ins)
		return
	}
	dst := t.formatRef(ins.To, ins.Cls, f)
	src1 := t.regOperand(a, ins.Cls, f, t.scratch())
	src2 := t.regOperand(b, ins.Cls, f, t.scratch())
	switch ins.Op {
	case ir.Oceqw:
		fmt.Fprintf(t.w(), "\txor %s, %s, %s\n", dst, src1, src2)
		fmt.Fprintf(t.w(), "\tsltiu %s, %s, 1\n", dst, dst)
	case ir.Ocnew:
		fmt.Fprintf(t.w(), "\txor %s, %s, %s\n", dst, src1, src2)
		fmt.Fprintf(t.w(), "\tsltu %s, %s, %s\n", dst, gprNames[X0], dst)
	case ir.Ocsltw:
		fmt.Fprintf(t.w(), "\tslt %s, %s, %s\n", dst, src1, src2)
	case ir.Ocsgtw:
		fmt.Fprintf(t.w(), "\tslt %s, %s, %s\n", dst, src2, src1)
	default:
		t.unsupported(ins)
	}
}

// emitJump writes the block terminator for RISC-V.
func (t *RISCV64Target) emitJump(b *ir.Block, f *ir.Function, next *ir.Block, stackSize int, useFrame bool) error {
	switch b.Jmp.Type {
	case ir.Jjmp:
		if b.S1 == nil {
			// ABI0 lowers integer returns to a plain jump with no successor.
			t.emitEpilogue(f, stackSize, useFrame)
		} else if b.S1 != next {
			fmt.Fprintf(t.w(), "\tj %s\n", blockLabel(f, b.S1))
		}
	case ir.Jret:
		t.emitEpilogue(f, stackSize, useFrame)
	case ir.Jhlt:
		fmt.Fprintf(t.w(), "\tunimp\n")
	case ir.Jjnz:
		return t.emitBranch(b, f, next)
	default:
		return fmt.Errorf("riscv64: unsupported terminator %v", b.Jmp.Type)
	}
	return nil
}

// emitBranch emits a conditional branch: jump to S1 when the condition is
// nonzero, otherwise to S2.
func (t *RISCV64Target) emitBranch(b *ir.Block, f *ir.Function, next *ir.Block) error {
	arg := b.Jmp.Arg
	if isImm(arg) {
		target := b.S1
		if immValue(arg, ir.Kw, f) == 0 {
			target = b.S2
		}
		if target != next {
			fmt.Fprintf(t.w(), "\tj %s\n", blockLabel(f, target))
		}
		return nil
	}
	cond := t.regOperand(arg, ir.Kw, f, t.scratch())
	zero := gprNames[X0]
	switch {
	case b.S1 == next:
		fmt.Fprintf(t.w(), "\tbeq %s, %s, %s\n", cond, zero, blockLabel(f, b.S2))
	case b.S2 == next:
		fmt.Fprintf(t.w(), "\tbne %s, %s, %s\n", cond, zero, blockLabel(f, b.S1))
	default:
		fmt.Fprintf(t.w(), "\tbne %s, %s, %s\n", cond, zero, blockLabel(f, b.S1))
		fmt.Fprintf(t.w(), "\tj %s\n", blockLabel(f, b.S2))
	}
	return nil
}

// scratch returns the register reserved for materializing immediates.
func (t *RISCV64Target) scratch() string {
	return gprNames[X31]
}

// isImm reports whether r is an integer immediate.
func isImm(r ir.Ref) bool {
	return r.Kind == ir.RInt || r.Kind == ir.RCon
}

// immValue returns the value of an immediate reference. Word-class values
// are sign-extended from 32 bits, matching the RV64 register convention.
func immValue(r ir.Ref, cls ir.Class, f *ir.Function) int64 {
	var v int64
	if r.Kind == ir.RCon {
		v = int64(f.Constants[r.Val].Val)
	} else {
		v = int64(int32(r.Val))
	}
	if cls == ir.Kw {
		v = int64(int32(v))
	}
	return v
}

// regOperand returns a register holding r. Immediates are materialized into
// scratch; other non-register operands are reported as unsupported.
func (t *RISCV64Target) regOperand(r ir.Ref, cls ir.Class, f *ir.Function, scratch string) string {
	switch {
	case r.Kind == ir.RReg || r.Kind == ir.RUndef:
		return t.formatRef(r, cls, f)
	case isImm(r):
		fmt.Fprintf(t.w(), "\tli %s, %d\n", scratch, immValue(r, cls, f))
		return scratch
	}
	if t.err == nil {
		t.err = fmt.Errorf("riscv64: unsupported operand kind %d", r.Kind)
	}
	return gprNames[X0]
}

// unsupported records the first instruction the RV64 backend cannot emit.
func (t *RISCV64Target) unsupported(ins ir.Instruction) {
	if t.err == nil {
		t.err = fmt.Errorf("riscv64: unsupported opcode %v", ins.Op)
	}
}

// emitPhi emits a phi instruction (SSA phi node).
// For RISC-V, phi nodes are typically handled by the register allocator
// and materialized as copies at block boundaries.
func (t *RISCV64Target) emitPhi(ins ir.Instruction, f *ir.Function) {
	// Phi nodes are lowered to copy instructions before emission
	// or handled by the basic block layout
	dst := t.formatRef(ins.To, ins.Cls, f)
	src1 := t.formatRef(ins.Arg[0], ins.Cls, f)
	fmt.Fprintf(t.w(), "\tcopy %s, %s\n", dst, src1)
}

// emitReturn emits a RISC-V return instruction.
func (t *RISCV64Target) emitReturn(ins ir.Instruction, f *ir.Function) {
	// Handle return values
	if ins.To.Kind != ir.RUndef {
		retReg := t.formatRef(ins.To, ins.Cls, f)
		fmt.Fprintf(t.w(), "\t%s\n", retReg)
	}
	fmt.Fprintf(t.w(), "\tret\n")
}

// formatReg formats a register ID for assembly output.
func (t *RISCV64Target) formatReg(r int) string {
	if r >= 0 && r <= 31 {
		return gprNames[r]
	}
	if r >= 32 && r < 64 {
		return fprNames[r-32]
	}
	return fmt.Sprintf("reg%d", r)
}

// formatRef turns a Ref into an assembly spelling for the given class.
func (t *RISCV64Target) formatRef(r ir.Ref, cls ir.Class, f *ir.Function) string {
	switch r.Kind {
	case ir.RReg:
		if r.Val == 0 {
			return "x0" // hardwired zero
		}
		if r.Val >= 32 && r.Val < 64 {
			return fprNames[r.Val-32]
		}
		return gprNames[r.Val]
	case ir.RCon:
		return fmt.Sprintf("#%d", f.Constants[r.Val].Val)
	case ir.RInt:
		return fmt.Sprintf("#%d", int32(r.Val))
	case ir.RSlot:
		return fmt.Sprintf("s%d", r.Val)
	case ir.RFrame:
		return fmt.Sprintf("frame%d", r.Val)
	case ir.RSym:
		idx := int(r.Val)
		name := fmt.Sprintf("sym_%d", r.Val)
		if idx < len(t.currentGlobals) {
			name = t.currentGlobals[idx]
		}
		return t.symPrefix() + name
	case ir.RArg:
		return fmt.Sprintf("arg%d", r.Val)
	case ir.RUndef:
		return "x0"
	default:
		return fmt.Sprintf("r%d", r.Val)
	}
}

// needsFrame reports whether the function needs a stack frame.
func needsFrame(f *ir.Function) bool {
	if f.FrameSize != 0 || len(f.CalleeSaved) != 0 {
		return true
	}
	for _, b := range f.Blocks {
		for _, ins := range b.Ins {
			switch ins.Op {
			case ir.Ocall, ir.Oalloc4, ir.Oalloc8, ir.Oalloc16:
				return true
			}
			for _, arg := range ins.Arg {
				if arg.Kind == ir.RArg {
					return true
				}
			}
		}
		if b.Jmp.Arg.Kind == ir.RArg {
			return true
		}
	}
	return false
}

// fail reports a fatal error.
func (t *RISCV64Target) fail(format string, a ...interface{}) {
	t.err = fmt.Errorf(format, a...)
}

// symPrefix returns the symbol prefix for the target.
// For RISC-V ELF, the prefix is empty (symbols are as-is).
func (t *RISCV64Target) symPrefix() string {
	return ""
}
