package riscv64

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/arch"
)

// Register IDs are consecutive: x0-x31 GPRs, f0-f31 FPRs.
// The first 32 IDs are GPRs; f0 starts at 32. This convention is shared by
// the register allocator and the emitter.
const (
	// GPR registers (x0-x31)
	X0 = iota
	X1
	X2
	X3
	X4
	X5  // a0
	X6  // a1
	X7  // a2
	X8  // a3
	X9  // a4
	X10 // a5
	X11 // a6
	X12 // a7
	X13 // t0 / s1
	X14 // t1
	X15 // t2
	X16 // s0 / fp
	X17 // s1
	X18 // s2
	X19 // s3
	X20 // s4
	X21 // s5
	X22 // s6
	X23 // s7
	X24 // s8
	X25 // s9
	X26 // s10
	X27 // s11
	X28 // t3
	X29 // t4
	X30 // ra (link register)
	X31 // t5

	// FPR registers (f0-f31), starts at 32
	V0  = iota + 32 // f0
	V1              // f1
	V2              // f2
	V3              // f3
	V4              // f4
	V5              // f5
	V6              // f6
	V7              // f7
	V8              // f8
	V9              // f9
	V10             // f10
	V11             // f11
	V12             // f12
	V13             // f13
	V14             // f14
	V15             // f15
	V16             // f16
	V17             // f17
	V18             // f18
	V19             // f19
	V20             // f20
	V21             // f21
	V22             // f22
	V23             // f23
	V24             // f24
	V25             // f25
	V26             // f26
	V27             // f27
	V28             // f28
	V29             // f29
	V30             // f30
	V31             // f31
)

var gprNames = []string{
	"x0", "x1", "x2", "x3", "x4", "x5", "x6", "x7",
	"x8", "x9", "x10", "x11", "x12", "x13", "x14", "x15",
	"x16", "x17", "x18", "x19", "x20", "x21", "x22", "x23",
	"x24", "x25", "x26", "x27", "x28", "x29", "x30", "x31",
}

var fprNames = []string{
	"f0", "f1", "f2", "f3", "f4", "f5", "f6", "f7",
	"f8", "f9", "f10", "f11", "f12", "f13", "f14", "f15",
	"f16", "f17", "f18", "f19", "f20", "f21", "f22", "f23",
	"f24", "f25", "f26", "f27", "f28", "f29", "f30", "f31",
}

// paramGPR are the integer argument registers a0-a7 (x5-x12).
var paramGPR = []int{X5, X6, X7, X8, X9, X10, X11, X12}

// paramFPR are the floating-point argument registers f0-f3.
var paramFPR = []int{V0, V1, V2, V3}

// RegName converts a numeric register ID to an assembly name.
func RegName(r int) string {
	if r >= 0 && r < 32 {
		return gprNames[r]
	}
	if r >= 32 && r < 64 {
		return fprNames[r-32]
	}
	return fmt.Sprintf("reg%d", r)
}

// Registers returns the RISC-V 64-bit RV64IMAFD register configuration
// used by the generic allocator and spiller.
func Registers() arch.RegConfig {
	return arch.RegConfig{
		GPRMask:       1<<32 - 1&^(1<<0),                                  // x1-x31 allocatable, x0 hardwired
		FPRMask:       ^uint64(1<<32 - 1),                                 // f0-f31 allocatable
		CallerSaved:   (1<<5-1)<<5 | ^uint64(1<<32-1)&^((1<<5-1)<<5|1<<5), // x1-x4, x13-x31
		CallArgs:      (1<<3 - 1) << 5,                                    // a0-a7 = x5-x12
		CalleeSaved:   ((1<<10)-1)<<15 | (1 << 5) - 1,                     // s0-s11 (x16-x27?) + ra
		GPRAllocOrder: gprAllocOrder,
		FPRAllocOrder: fprAllocOrder,
		GPRSpillLimit: 32,
		FPRSpillLimit: 32,
		CallLiveGPR:   4,
		CallLiveFPR:   4,
	}
}
