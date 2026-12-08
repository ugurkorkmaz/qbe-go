package arm64

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/arch"
)

// Register IDs are consecutive: X0..X30, SP, then V0..V31.
// The first 32 IDs are GPRs; V0 starts at 32. This convention is shared by
// the register allocator and the emitter.
const (
	X0 = iota
	X1
	X2
	X3
	X4
	X5
	X6
	X7
	X8
	X9
	X10
	X11
	X12
	X13
	X14
	X15
	X16
	X17
	X18
	X19
	X20
	X21
	X22
	X23
	X24
	X25
	X26
	X27
	X28
	X29 // FP
	X30 // LR
	SP  // Stack Pointer
	V0  // Floating point 0
	V1
	V2
	V3
	V4
	V5
	V6
	V7
	V8
	V9
	V10
	V11
	V12
	V13
	V14
	V15
	V16
	V17
	V18
	V19
	V20
	V21
	V22
	V23
	V24
	V25
	V26
	V27
	V28
	V29
	V30
	V31
)

var gprNames = []string{
	"x0", "x1", "x2", "x3", "x4", "x5", "x6", "x7",
	"x8", "x9", "x10", "x11", "x12", "x13", "x14", "x15",
	"x16", "x17", "x18", "x19", "x20", "x21", "x22", "x23",
	"x24", "x25", "x26", "x27", "x28", "x29", "x30", "sp",
}

var gpr32Names = []string{
	"w0", "w1", "w2", "w3", "w4", "w5", "w6", "w7",
	"w8", "w9", "w10", "w11", "w12", "w13", "w14", "w15",
	"w16", "w17", "w18", "w19", "w20", "w21", "w22", "w23",
	"w24", "w25", "w26", "w27", "w28", "w29", "w30", "wsp",
}

// AAPCS64 registers used for the first eight integer and floating arguments.
// Later arguments use the stack. env uses X9 separately.
var paramGPR = []int{X0, X1, X2, X3, X4, X5, X6, X7}
var paramFPR = []int{V0, V1, V2, V3, V4, V5, V6, V7}

// Register file bounds used by codegen and spilling.
func (t *ARM64Target) GPR0() int { return X0 }
func (t *ARM64Target) NGPR() int { return 31 }
func (t *ARM64Target) FPR0() int { return V0 }
func (t *ARM64Target) NFPR() int { return 32 }

// RegName converts a numeric register ID to an assembly name.
func (t *ARM64Target) RegName(r int) string {
	if r >= 0 && r < 32 {
		return gprNames[r]
	}
	if r >= V0 && r < V0+32 {
		return fmt.Sprintf("d%d", r-V0)
	}
	return fmt.Sprintf("reg%d", r)
}

// Registers returns the AAPCS64 register configuration used by the generic
// allocator and spiller.
func (t *ARM64Target) Registers() arch.RegConfig {
	return arch.RegConfig{
		GPRMask:       1<<32 - 1,
		FPRMask:       ^uint64(1<<32 - 1),
		CallerSaved:   (1<<19 - 1) | (0xff << 32) | (0xffff << 48),
		CallArgs:      (1<<10 - 1) | (0xff << 32),
		CalleeSaved:   ((1<<10)-1)<<19 | ((1<<8)-1)<<40,
		GPRAllocOrder: gprAllocOrder,
		FPRAllocOrder: fprAllocOrder,
		GPRSpillLimit: 22,
		FPRSpillLimit: 28,
		CallLiveGPR:   2,
		CallLiveFPR:   2,
	}
}

var (
	gprAllocOrder = []int{
		8, 9, 10, 11, 12, 13,
		0, 1, 2, 3, 4, 5, 6, 7,
		19, 20, 21, 22, 23, 24, 25, 26, 27, 28,
	}
	fprAllocOrder = []int{
		48, 49, 50, 51, 52, 53, 54, 55, 56, 57, 58, 59, 60, 61,
		32, 33, 34, 35, 36, 37, 38, 39,
		40, 41, 42, 43, 44, 45, 46, 47,
	}
)
