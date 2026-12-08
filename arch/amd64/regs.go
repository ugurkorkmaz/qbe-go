package amd64

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/arch"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// AMD64 specific register constants according to the System V ABI.
const (
	RAX = iota
	RCX
	RDX
	RBX
	RSP
	RBP
	RSI
	RDI
	R8
	R9
	R10
	R11 // emitter scratch, not available to the allocator
	R12
	R13
	R14
	R15
	XMM0
	XMM1
	XMM2
	XMM3
	XMM4
	XMM5
	XMM6
	XMM7
)

var gprNames = []string{
	"rax", "rcx", "rdx", "rbx", "rsp", "rbp", "rsi", "rdi",
	"r8", "r9", "r10", "r11", "r12", "r13", "r14", "r15",
}

var gpr32Names = []string{
	"eax", "ecx", "edx", "ebx", "esp", "ebp", "esi", "edi",
	"r8d", "r9d", "r10d", "r11d", "r12d", "r13d", "r14d", "r15d",
}

var gpr8Names = []string{
	"al", "cl", "dl", "bl", "spl", "bpl", "sil", "dil",
	"r8b", "r9b", "r10b", "r11b", "r12b", "r13b", "r14b", "r15b",
}

var gpr16Names = []string{
	"ax", "cx", "dx", "bx", "sp", "bp", "si", "di",
	"r8w", "r9w", "r10w", "r11w", "r12w", "r13w", "r14w", "r15w",
}

// System V ABI parameter/argument registers.
var sysvGPR = []int{RDI, RSI, RDX, RCX, R8, R9}

var sysvFPR = []int{XMM0, XMM1, XMM2, XMM3, XMM4, XMM5, XMM6, XMM7}

// Registers returns the System V register configuration used by the generic
// allocator and spiller.
func (t *AMD64Target) Registers() arch.RegConfig {
	return arch.RegConfig{
		GPRMask: 1<<16 - 1,
		FPRMask: 0xff << 16,
		CallerSaved: (1 << 0) | (1 << 1) | (1 << 2) | (1 << 6) | (1 << 7) |
			(1 << 8) | (1 << 9) | (1 << 10) | (1 << 11) | (0xff << 16),
		// GPR argument registers are implicit uses at calls. FPR arguments
		// are staged through memory by ABI lowering, so marking all XMM
		// registers live at every call would over-constrain float code.
		CallArgs:    (1 << 1) | (1 << 2) | (1 << 6) | (1 << 7) | (1 << 8) | (1 << 9),
		CalleeSaved: (1 << 3) | (1 << 5) | (1 << 12) | (1 << 13) | (1 << 14) | (1 << 15),
		// RAX, RCX, and RDX are reserved for the emitter's division,
		// shift, and comparison sequences; R11 is the general scratch.
		GPRAllocOrder: []int{
			RSI, RDI, R8, R9, R10, RBX, R12, R13, R14, R15,
		},
		FPRAllocOrder: []int{XMM0, XMM1, XMM2, XMM3, XMM4, XMM5, XMM6, XMM7},
		GPRSpillLimit: 9,
		FPRSpillLimit: 8,
		// RBX and R12-R15 are the allocatable callee-saved GPRs. System V
		// has no callee-saved XMM registers, so float values live across a
		// call must always spill.
		CallLiveGPR: 5,
		CallLiveFPR: 0,
	}
}

// RegName converts a numeric register ID to an assembly name.
func (t *AMD64Target) RegName(r int) string {
	if r >= 0 && r < 16 {
		return gprNames[r]
	}
	if r >= XMM0 && r < XMM0+8 {
		return fmt.Sprintf("xmm%d", r-XMM0)
	}
	return fmt.Sprintf("reg%d", r)
}

// Reg32 formats a GPR ID using its 32-bit register name.
func (t *AMD64Target) Reg32(r int) string {
	if r >= 0 && r < 16 {
		return gpr32Names[r]
	}
	return t.RegName(r)
}

// Reg8 formats a GPR ID using its 8-bit register name.
func (t *AMD64Target) Reg8(r int) string {
	if r >= 0 && r < 16 {
		return gpr8Names[r]
	}
	return "al"
}

// Reg16 formats a GPR ID using its 16-bit register name.
func (t *AMD64Target) Reg16(r int) string {
	if r >= 0 && r < 16 {
		return gpr16Names[r]
	}
	return "ax"
}

func (t *AMD64Target) scratchReg(cls ir.Class) string {
	if cls == ir.Kw || cls == ir.Kb || cls == ir.Kh {
		return "%r11d"
	}
	return "%r11"
}

// operandScratch returns the emitter scratch register for an operand in the
// given class. The 32-bit forms are required because most instructions here
// are emitted with an l suffix for words.
func (t *AMD64Target) operandScratch(cls ir.Class, second bool) string {
	wide := cls == ir.Kl || cls.IsFloat()
	if second {
		if wide {
			return scratchGPR2
		}
		return "%eax"
	}
	if wide {
		return scratchGPR
	}
	return "%r11d"
}

func (t *AMD64Target) asmReg(r int) string { return "%" + t.RegName(r) }
