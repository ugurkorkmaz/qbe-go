package riscv64

import (
	"fmt"
	"io"

	"github.com/ugurkorkmaz/qbe-go/arch"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// RISCV64Target is the concrete RISC-V 64-bit backend state.
// The zero value emits Linux/ELF RV64IMAFD assembly.
type RISCV64Target struct {
	Debug      bool      // emit .file/.loc source line directives
	SourceFile string    // source path used by debug line directives
	Out        io.Writer // assembly sink; stdout when nil

	currentGlobals []string        // globals list used to resolve RSym references
	pendingCmp     *ir.Instruction // comparison delayed for branch fusion
	err            error           // first unsupported-opcode/data error
	abiErr         error           // first unsupported ABI shape, set by ABI0
}

// Name returns the CLI target name: "riscv64" for Linux ELF mode.
func (t *RISCV64Target) Name() string {
	return "riscv64"
}

// RegName formats a register ID for assembly output.
func (t *RISCV64Target) RegName(r int) string {
	if r >= 0 && r <= 31 {
		return gprNames[r]
	}
	if r >= 32 && r < 64 {
		return fprNames[r-32]
	}
	return fmt.Sprintf("reg%d", r)
}

// Registers returns the RISC-V 64-bit register configuration used by the
// generic allocator and spiller.
//
// Allocatable GPRs are t0-t5 (x5-x7, x28-x30), a0-a7 (x10-x17), and
// s0-s11 (x8-x9, x18-x27). x0 (zero), x1 (ra), x2 (sp), x3 (gp), x4 (tp),
// and x31 (t6, reserved as the emitter's scratch register for immediates)
// are never allocated.
func (t *RISCV64Target) Registers() arch.RegConfig {
	const (
		callerSaved = 1<<5 | 1<<6 | 1<<7 | 1<<28 | 1<<29 | 1<<30 | (1<<8-1)<<10
		callArgs    = (1<<8 - 1) << 10
		calleeSaved = 1<<8 | 1<<9 | (1<<10-1)<<18
		allocGPR    = callerSaved | calleeSaved
	)
	return arch.RegConfig{
		GPRMask:       allocGPR,
		FPRMask:       ^uint64(1<<32 - 1), // f0-f31 allocatable
		CallerSaved:   callerSaved | 1<<1,
		CallArgs:      callArgs,
		CalleeSaved:   calleeSaved,
		GPRAllocOrder: gprAllocOrder,
		FPRAllocOrder: fprAllocOrder,
		GPRSpillLimit: 32,
		FPRSpillLimit: 32,
		CallLiveGPR:   4,
		CallLiveFPR:   4,
	}
}

// gprAllocOrder prefers caller-saved temporaries and argument registers so
// that short-lived values do not force callee-saved spills.
var gprAllocOrder = []int{
	5, 6, 7, 28, 29, 30,
	10, 11, 12, 13, 14, 15, 16, 17,
	8, 9, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27,
}

var fprAllocOrder = []int{
	31, 30, 29, 28, 27, 26, 25, 24,
	23, 22, 21, 20, 19, 18, 17, 16,
	15, 14, 13, 12, 11, 10, 9, 8,
	7, 6, 5, 4, 3, 2, 1, 0,
}

// Simplify applies target-specific peepholes before generic optimization
// and register allocation.
func (t *RISCV64Target) Simplify(f *ir.Function) {
}

// w returns the configured output or stdout.
func (t *RISCV64Target) w() io.Writer {
	if t.Out != nil {
		return t.Out
	}
	return io.Discard
}

// markSymbol records a symbol defined in this translation unit.
func (t *RISCV64Target) markSymbol(name string, exported bool) {
	if t.currentGlobals == nil {
		t.currentGlobals = make([]string, 0)
	}
	if exported {
		t.currentGlobals = append(t.currentGlobals, name)
	}
}
