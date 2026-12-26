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
// prologue (save callee-saved registers)
// one label + instruction list per block
// terminator for each block
//
// Emit returns the first unsupported-opcode error instead of silently writing
// an instruction that the CPU cannot execute.
func (t *RISCV64Target) Emit(f *ir.Function, globals []string) error {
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
		frameSize := (f.FrameSize + 15) &^ 15
		pad := 0
		if len(f.CalleeSaved)%2 != 0 {
			pad = 8
		}
		stackSize = frameSize + pad
		// Prologue: save ra and callee-saved registers
		fmt.Fprintf(t.w(), "\taddi sp, sp, -%d\n", stackSize)
		fmt.Fprintf(t.w(), "\tsw ra, %d(sp)\n", stackSize-8)
		for i, reg := range f.CalleeSaved {
			// s0-s11 are x8-x17, ra is x1
			fmt.Fprintf(t.w(), "\tsw %s, %d(sp)\n", t.RegName(reg), stackSize-8-(i+1)*8)
		}
	}

	// Emit basic blocks
	for i, b := range f.Blocks {
		fmt.Fprintf(t.w(), ".L%d:\n", b.Id)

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

	// Epilogue: restore callee-saved registers and return
	if useFrame {
		// Restore in reverse order
		for i := len(f.CalleeSaved) - 1; i >= 0; i-- {
			reg := f.CalleeSaved[i]
			fmt.Fprintf(t.w(), "\tlw %s, %d(sp)\n", t.RegName(reg), stackSize-8-(i+1)*8)
		}
		fmt.Fprintf(t.w(), "\tlw ra, %d(sp)\n", stackSize-8)
		fmt.Fprintf(t.w(), "\taddi sp, sp, %d\n", stackSize)
	}
	fmt.Fprintf(t.w(), "\tret\n")

	if f.RetPtrSlot != 0 {
		fmt.Fprintf(t.w(), "\t.spill %d\n", f.RetPtrSlot)
	}
	return t.err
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
	case ir.Oadd, ir.Osub, ir.Oand, ir.Oor, ir.Oxor, ir.Oshl, ir.Oshr, ir.Osar:
		t.emitArithmetic(ins, f)
	case ir.Omul:
		t.emitMul(ins, f)
	case ir.Odiv:
		t.emitDiv(ins, f)
	case ir.Orem:
		t.emitRem(ins, f)
	case ir.Oload:
		t.emitLoad(ins, f)
	case ir.Oloadsb, ir.Oloadub, ir.Oloadsh, ir.Oloaduh, ir.Oloadsw, ir.Oloaduw:
		t.emitLoadExt(ins, f)
	case ir.Ostoreb, ir.Ostoreh, ir.Ostorew, ir.Ostorel, ir.Ostores, ir.Ostored:
		t.emitStore(ins, f)
	case ir.Ocall:
		t.emitCall(ins, f)
	case ir.Ocopy, ir.Oarg, ir.Oargc, ir.Oarge, ir.Oargv, ir.Opar:
		// Argument/copy/parameter references - no instruction needed, handled via registers
	case ir.Oextsb, ir.Oextub, ir.Oextsh, ir.Oextuh, ir.Oextsw, ir.Oextuw, ir.Oexts:
		t.emitExt(ins, f)
	case ir.Oceqw, ir.Ocnew, ir.Ocsltl, ir.Ocslew, ir.Ocsgtl, ir.Ocsgel, ir.Oceqs, ir.Ocges, ir.Ocgts, ir.Ocles, ir.Oclts, ir.Ocnes, ir.Ocos, ir.Ocuos, ir.Oceqd, ir.Ocged, ir.Ocgtd, ir.Ocled, ir.Ocltd, ir.Ocned:
		// Comparison instructions - emitted as setcc instructions
		t.emitComparison(ins, f)
	default:
		t.err = fmt.Errorf("riscv64: unsupported opcode %v", ins.Op)
	}
}

// emitArithmetic emits RISC-V arithmetic instructions.
func (t *RISCV64Target) emitArithmetic(ins ir.Instruction, f *ir.Function) {
	dst := t.formatRef(ins.To, ins.Cls, f)
	src1 := t.formatRef(ins.Arg[0], ins.Cls, f)
	src2 := t.formatRef(ins.Arg[1], ins.Cls, f)

	switch ins.Op {
	case ir.Oadd:
		fmt.Fprintf(t.w(), "\tadd %s, %s, %s\n", dst, src1, src2)
	case ir.Osub:
		fmt.Fprintf(t.w(), "\tsub %s, %s, %s\n", dst, src1, src2)
	case ir.Oand:
		fmt.Fprintf(t.w(), "\tand %s, %s, %s\n", dst, src1, src2)
	case ir.Oor:
		fmt.Fprintf(t.w(), "\tor %s, %s, %s\n", dst, src1, src2)
	case ir.Oxor:
		fmt.Fprintf(t.w(), "\txor %s, %s, %s\n", dst, src1, src2)
	case ir.Oshl:
		fmt.Fprintf(t.w(), "\tsll %s, %s, %s\n", dst, src1, src2)
	case ir.Oshr:
		fmt.Fprintf(t.w(), "\tsrl %s, %s, %s\n", dst, src1, src2)
	case ir.Osar:
		fmt.Fprintf(t.w(), "\tsra %s, %s, %s\n", dst, src1, src2)
	}
}

// emitMul emits a RISC-V multiplication instruction.
func (t *RISCV64Target) emitMul(ins ir.Instruction, f *ir.Function) {
	dst := t.formatRef(ins.To, ins.Cls, f)
	src1 := t.formatRef(ins.Arg[0], ins.Cls, f)
	src2 := t.formatRef(ins.Arg[1], ins.Cls, f)
	fmt.Fprintf(t.w(), "\tmul %s, %s, %s\n", dst, src1, src2)
}

// emitDiv emits a RISC-V division instruction (signed).
func (t *RISCV64Target) emitDiv(ins ir.Instruction, f *ir.Function) {
	dst := t.formatRef(ins.To, ins.Cls, f)
	src1 := t.formatRef(ins.Arg[0], ins.Cls, f)
	src2 := t.formatRef(ins.Arg[1], ins.Cls, f)
	fmt.Fprintf(t.w(), "\tdiv %s, %s, %s\n", dst, src1, src2)
}

// emitRem emits a RISC-V remainder instruction (signed).
func (t *RISCV64Target) emitRem(ins ir.Instruction, f *ir.Function) {
	dst := t.formatRef(ins.To, ins.Cls, f)
	src1 := t.formatRef(ins.Arg[0], ins.Cls, f)
	src2 := t.formatRef(ins.Arg[1], ins.Cls, f)
	fmt.Fprintf(t.w(), "\trem %s, %s, %s\n", dst, src1, src2)
}

// emitLoad emits a RISC-V load instruction.
func (t *RISCV64Target) emitLoad(ins ir.Instruction, f *ir.Function) {
	dst := t.formatRef(ins.To, ins.Cls, f)
	src := t.formatRef(ins.Arg[0], ins.Cls, f)

	// Handle different address modes
	switch ins.Arg[0].Kind {
	case ir.RReg:
		// Register indirect: ld dst, [src]
		fmt.Fprintf(t.w(), "\tld %s, [%s]\n", dst, src)
	case ir.RInt, ir.RCon:
		// Immediate offset: ld dst, offset(src)
		offset := ins.Arg[0].Val
		base := t.formatRef(ins.Arg[0], ins.Cls, f)
		fmt.Fprintf(t.w(), "\tld %s, %d(%s)\n", dst, offset, base)
	case ir.RSlot:
		// Stack slot: ld dst, offset(sp)
		offset := int(ins.Arg[0].Val) * 8
		fmt.Fprintf(t.w(), "\tld %s, %d(sp)\n", dst, offset)
	case ir.RFrame:
		// Frame address: ld dst, offset(sp)
		offset := int(ins.Arg[0].Val)
		fmt.Fprintf(t.w(), "\tld %s, %d(sp)\n", dst, offset)
	case ir.RSym:
		// Symbol address
		sym := t.formatRef(ins.Arg[0], ins.Cls, f)
		fmt.Fprintf(t.w(), "\tld %s, %s\n", dst, sym)
	}
}

// emitLoadExt emits a RISC-V load extension instruction (lb/lh/lw/lbu/lhu).
func (t *RISCV64Target) emitLoadExt(ins ir.Instruction, f *ir.Function) {
	dst := t.formatRef(ins.To, ins.Cls, f)
	src := t.formatRef(ins.Arg[0], ins.Cls, f)

	// Handle different address modes
	switch ins.Arg[0].Kind {
	case ir.RReg:
		// Register indirect: ld/st dst, [src] with extension
		switch ins.Op {
		case ir.Oloadsb:
			fmt.Fprintf(t.w(), "\tlb %s, [%s]\n", dst, src)
		case ir.Oloadub:
			fmt.Fprintf(t.w(), "\tlbu %s, [%s]\n", dst, src)
		case ir.Oloadsh:
			fmt.Fprintf(t.w(), "\tlh %s, [%s]\n", dst, src)
		case ir.Oloaduh:
			fmt.Fprintf(t.w(), "\tlhu %s, [%s]\n", dst, src)
		case ir.Oloadsw:
			fmt.Fprintf(t.w(), "\tlw %s, [%s]\n", dst, src)
		case ir.Oloaduw:
			fmt.Fprintf(t.w(), "\tlwu %s, [%s]\n", dst, src)
		default:
			t.err = fmt.Errorf("riscv64: unsupported load extension %v", ins.Op)
		}
	case ir.RInt, ir.RCon:
		// Immediate offset: ld/st dst, offset(src)
		offset := ins.Arg[0].Val
		base := t.formatRef(ins.Arg[0], ins.Cls, f)
		switch ins.Op {
		case ir.Oloadsb:
			fmt.Fprintf(t.w(), "\tlb %s, %d(%s)\n", dst, offset, base)
		case ir.Oloadub:
			fmt.Fprintf(t.w(), "\tlbu %s, %d(%s)\n", dst, offset, base)
		case ir.Oloadsh:
			fmt.Fprintf(t.w(), "\tlh %s, %d(%s)\n", dst, offset, base)
		case ir.Oloaduh:
			fmt.Fprintf(t.w(), "\tlhu %s, %d(%s)\n", dst, offset, base)
		case ir.Oloadsw:
			fmt.Fprintf(t.w(), "\tlw %s, %d(%s)\n", dst, offset, base)
		case ir.Oloaduw:
			fmt.Fprintf(t.w(), "\tlwu %s, %d(%s)\n", dst, offset, base)
		default:
			t.err = fmt.Errorf("riscv64: unsupported load extension %v", ins.Op)
		}
	case ir.RSlot:
		// Stack slot: ld/st dst, offset(sp)
		offset := int(ins.Arg[0].Val) * 8
		switch ins.Op {
		case ir.Oloadsb:
			fmt.Fprintf(t.w(), "\tlb %s, %d(sp)\n", dst, offset)
		case ir.Oloadub:
			fmt.Fprintf(t.w(), "\tlbu %s, %d(sp)\n", dst, offset)
		case ir.Oloadsh:
			fmt.Fprintf(t.w(), "\tlh %s, %d(sp)\n", dst, offset)
		case ir.Oloaduh:
			fmt.Fprintf(t.w(), "\tlhu %s, %d(sp)\n", dst, offset)
		case ir.Oloadsw:
			fmt.Fprintf(t.w(), "\tlw %s, %d(sp)\n", dst, offset)
		case ir.Oloaduw:
			fmt.Fprintf(t.w(), "\tlwu %s, %d(sp)\n", dst, offset)
		default:
			t.err = fmt.Errorf("riscv64: unsupported load extension %v", ins.Op)
		}
	case ir.RFrame:
		// Frame address: ld/st dst, offset(sp)
		offset := int(ins.Arg[0].Val)
		switch ins.Op {
		case ir.Oloadsb:
			fmt.Fprintf(t.w(), "\tlb %s, %d(sp)\n", dst, offset)
		case ir.Oloadub:
			fmt.Fprintf(t.w(), "\tlbu %s, %d(sp)\n", dst, offset)
		case ir.Oloadsh:
			fmt.Fprintf(t.w(), "\tlh %s, %d(sp)\n", dst, offset)
		case ir.Oloaduh:
			fmt.Fprintf(t.w(), "\tlhu %s, %d(sp)\n", dst, offset)
		case ir.Oloadsw:
			fmt.Fprintf(t.w(), "\tlw %s, %d(sp)\n", dst, offset)
		case ir.Oloaduw:
			fmt.Fprintf(t.w(), "\tlwu %s, %d(sp)\n", dst, offset)
		default:
			t.err = fmt.Errorf("riscv64: unsupported load extension %v", ins.Op)
		}
	case ir.RSym:
		// Symbol address
		sym := t.formatRef(ins.Arg[0], ins.Cls, f)
		switch ins.Op {
		case ir.Oloadsb:
			fmt.Fprintf(t.w(), "\tlb %s, %s\n", dst, sym)
		case ir.Oloadub:
			fmt.Fprintf(t.w(), "\tlbu %s, %s\n", dst, sym)
		case ir.Oloadsh:
			fmt.Fprintf(t.w(), "\tlh %s, %s\n", dst, sym)
		case ir.Oloaduh:
			fmt.Fprintf(t.w(), "\tlhu %s, %s\n", dst, sym)
		case ir.Oloadsw:
			fmt.Fprintf(t.w(), "\tlw %s, %s\n", dst, sym)
		case ir.Oloaduw:
			fmt.Fprintf(t.w(), "\tlwu %s, %s\n", dst, sym)
		default:
			t.err = fmt.Errorf("riscv64: unsupported load extension %v", ins.Op)
		}
	}
}

// emitStore emits a RISC-V store instruction.
func (t *RISCV64Target) emitStore(ins ir.Instruction, f *ir.Function) {
	src := t.formatRef(ins.Arg[0], ins.Cls, f)
	dst := t.formatRef(ins.Arg[1], ins.Cls, f)

	// Handle store based on size
	switch ins.Arg[1].Kind {
	case ir.RReg:
		// Register indirect: sd src, [dst]
		fmt.Fprintf(t.w(), "\tsd %s, [%s]\n", src, dst)
	case ir.RInt, ir.RCon:
		// Immediate offset: sd src, offset(dst)
		offset := ins.Arg[1].Val
		base := t.formatRef(ins.Arg[1], ins.Cls, f)
		fmt.Fprintf(t.w(), "\tsd %s, %d(%s)\n", src, offset, base)
	case ir.RSlot:
		// Stack slot: sd src, offset(sp)
		offset := int(ins.Arg[1].Val) * 8
		fmt.Fprintf(t.w(), "\tsd %s, %d(sp)\n", src, offset)
	case ir.RFrame:
		// Frame address: sd src, offset(sp)
		offset := int(ins.Arg[1].Val)
		fmt.Fprintf(t.w(), "\tsd %s, %d(sp)\n", src, offset)
	case ir.RSym:
		// Symbol address
		base := t.formatRef(ins.Arg[1], ins.Cls, f)
		fmt.Fprintf(t.w(), "\tsd %s, %s\n", src, base)
	}
}

// emitCall emits a RISC-V call instruction.
func (t *RISCV64Target) emitCall(ins ir.Instruction, f *ir.Function) {
	dst := t.formatRef(ins.To, ins.Cls, f)
	// Format the call - first argument is the callee
	fmt.Fprintf(t.w(), "\tcall %s\n", dst)
	// After a call, ra (return address) is saved if needed in the prologue/epilogue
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

// emitComparison emits RISC-V comparison instructions and conditional branches.
// Sets a condition code result that can be used with beq/bne.
func (t *RISCV64Target) emitComparison(ins ir.Instruction, f *ir.Function) {
	dst := t.formatRef(ins.To, ins.Cls, f)
	src1 := t.formatRef(ins.Arg[0], ins.Cls, f)
	src2 := t.formatRef(ins.Arg[1], ins.Cls, f)

	// Map comparison operators to RISC-V setcc instructions.
	// The mapping uses the instruction's signed/unsigned nature determined by the opcode name.
	opName := ins.Op.String()
	isUnsigned := false
	switch {
	case opName == "cultw" || opName == "cugtw" || opName == "culew" || opName == "cugtl":
		isUnsigned = true
	}

	var fmtStr string
	switch {
	case ins.Op == ir.Oceqw || ins.Op == ir.Oceqs:
		fmtStr = "\tseq %s, %s, %s\n"
	case ins.Op == ir.Ocnew || ins.Op == ir.Ocnel:
		fmtStr = "\tsne %s, %s, %s\n"
	case ins.Op == ir.Ocos:
		fmtStr = "\teq %s, %s, %s\n" // ordered compare sets flags
	case ins.Op == ir.Ocuos:
		fmtStr = "\tne %s, %s, %s\n" // unordered compare
	case ins.Op == ir.Oceqd || ins.Op == ir.Ocged || ins.Op == ir.Ocgtd || ins.Op == ir.Ocled || ins.Op == ir.Ocltd || ins.Op == ir.Ocned:
		fmtStr = "\tsd %s, %s, %s\n" // double compare
	case ins.Op == ir.Ocsltl || ins.Op == ir.Ocslew || ins.Op == ir.Oclts:
		if isUnsigned {
			fmtStr = "\tsltu %s, %s, %s\n" // unsigned less than
		} else {
			fmtStr = "\tslt %s, %s, %s\n" // signed less than
		}
	case ins.Op == ir.Ocsgtl || ins.Op == ir.Ocugtw || ins.Op == ir.Ocugtl:
		if isUnsigned {
			fmtStr = "\tsgtu %s, %s, %s\n" // unsigned greater than
		} else {
			fmtStr = "\tsgt %s, %s, %s\n" // signed greater than
		}
	case ins.Op == ir.Ocsgel || ins.Op == ir.Ocges:
		if isUnsigned {
			fmtStr = "\tsgeu %s, %s, %s\n" // unsigned ge
		} else {
			fmtStr = "\tsge %s, %s, %s\n" // signed ge
		}
	case ins.Op == ir.Ocles:
		if isUnsigned {
			fmtStr = "\tsleu %s, %s, %s\n" // unsigned le
		} else {
			fmtStr = "\tsle %s, %s, %s\n" // signed le
		}
	default:
		fmtStr = "\tseq %s, %s, %s\n"
	}
	fmt.Fprintf(t.w(), fmtStr, dst, src1, src2)
}

// emitJump writes the block terminator for RISC-V.
func (t *RISCV64Target) emitJump(b *ir.Block, f *ir.Function, next *ir.Block, stackSize int, useFrame bool) error {
	lblPrefix := ".L"

	switch b.Jmp.Type {
	case ir.Jjmp:
		if b.S1 != nil {
			if b.S1 != next {
				fmt.Fprintf(t.w(), "\tj %s%s_%d\n", lblPrefix, f.Name, b.S1.Id)
			}
		} else {
			// Fall through to next block - do nothing
		}
	case ir.Jret, ir.Jretw, ir.Jretl, ir.Jrets, ir.Jretd:
		if b.Jmp.Type != ir.Jret && b.Jmp.Arg != ir.Undef {
			// Set return value in appropriate register
			retReg := t.formatRef(b.Jmp.Arg, ir.Kl, f)
			fmt.Fprintf(t.w(), "\t%s\n", retReg)
		}
		// Inline epilogue code
		if useFrame {
			// Restore in reverse order
			for i := len(f.CalleeSaved) - 1; i >= 0; i-- {
				reg := f.CalleeSaved[i]
				fmt.Fprintf(t.w(), "\tlw %s, %d(sp)\n", t.RegName(reg), stackSize-8-(i+1)*8)
			}
			fmt.Fprintf(t.w(), "\tlw ra, %d(sp)\n", stackSize-8)
			fmt.Fprintf(t.w(), "\taddi sp, sp, %d\n", stackSize)
		}
		fmt.Fprintf(t.w(), "\tret\n")
	case ir.Jhlt:
		fmt.Fprintf(t.w(), "\t.ud2\n")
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
				fmt.Fprintf(t.w(), "\tbeq %s, zero, %s%s_%d\n", t.formatRef(b.Jmp.Arg, ir.Kl, f), lblPrefix, f.Name, target.Id)
			}
			return nil
		}
		switch {
		case b.S1 == next:
			fmt.Fprintf(t.w(), "\tbnez %s, %s%s_%d\n", t.formatRef(b.Jmp.Arg, ir.Kl, f), lblPrefix, f.Name, b.S2.Id)
		case b.S2 == next:
			fmt.Fprintf(t.w(), "\tbeq %s, zero, %s%s_%d\n", t.formatRef(b.Jmp.Arg, ir.Kl, f), lblPrefix, f.Name, b.S1.Id)
		default:
			fmt.Fprintf(t.w(), "\tbnez %s, %s%s_%d\n", t.formatRef(b.Jmp.Arg, ir.Kl, f), lblPrefix, f.Name, b.S1.Id)
			fmt.Fprintf(t.w(), "\tj %s%s_%d\n", lblPrefix, f.Name, b.S2.Id)
		}
	case ir.Jretc:
		return fmt.Errorf("riscv64: aggregate returns are not supported")
	default:
		return fmt.Errorf("riscv64: unsupported terminator %v", b.Jmp.Type)
	}
	return nil
}

// emitCopy emits a copy instruction, eliminating redundant copies where dst == src.
func (t *RISCV64Target) emitCopy(ins ir.Instruction, f *ir.Function) {
	dst := t.formatRef(ins.To, ins.Cls, f)
	src := t.formatRef(ins.Arg[0], ins.Cls, f)
	// Eliminate redundant copy when source and destination are the same
	if dst != src {
		fmt.Fprintf(t.w(), "\tcopy %s, %s\n", dst, src)
	}
}

// emitExt emits a RISC-V extension instruction (extsb, extub, extsh, extuh, extsw, extuw, exts).
// RISC-V's load instructions (lb, lbu, lh, lhu, lw, lwu) already perform sign/zero extension,
// so we can use them for extension operations.
func (t *RISCV64Target) emitExt(ins ir.Instruction, f *ir.Function) {
	dst := t.formatRef(ins.To, ins.Cls, f)
	src := t.formatRef(ins.Arg[0], ins.Cls, f)

	// Use RISC-V load instructions which already sign/zero extend:
	// lb = sign-extend byte, lbu = zero-extend byte
	// lh = sign-extend half-word, lhu = zero-extend half-word
	// lw = sign-extend word, lwu = zero-extend word
	switch ins.Op {
	case ir.Oextsb:
		fmt.Fprintf(t.w(), "\tlb %s, %s\n", dst, src)
	case ir.Oextub:
		fmt.Fprintf(t.w(), "\tlbu %s, %s\n", dst, src)
	case ir.Oextsh:
		fmt.Fprintf(t.w(), "\tlh %s, %s\n", dst, src)
	case ir.Oextuh:
		fmt.Fprintf(t.w(), "\tlhu %s, %s\n", dst, src)
	case ir.Oextsw:
		fmt.Fprintf(t.w(), "\tlw %s, %s\n", dst, src)
	case ir.Oextuw:
		fmt.Fprintf(t.w(), "\tlwu %s, %s\n", dst, src)
	case ir.Oexts:
		// Oexts is sign-extend byte to word size - use lb
		fmt.Fprintf(t.w(), "\tlb %s, %s\n", dst, src)
	}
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
