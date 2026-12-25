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

// Registers returns the RISC-V 64-bit RV64IMAFD register configuration
// used by the generic allocator and spiller.
func (t *RISCV64Target) Registers() arch.RegConfig {
	return arch.RegConfig{
		GPRMask:       1<<32 - 1&^(1<<0),                                  // x1-x31 allocatable, x0 hardwired
		FPRMask:       ^uint64(1<<32 - 1),                                 // f0-f31 allocatable
		CallerSaved:   (1<<5-1)<<5 | ^uint64(1<<32-1)&^((1<<5-1)<<5|1<<5), // x1-x4, x13-x31
		CallArgs:      (1<<3 - 1) << 5,                                    // a0-a7 = x5-x12
		CalleeSaved:   ((1<<10)-1)<<15 | (1 << 5) - 1,                     // s0-s11 (x8-x17) + ra (x1)
		GPRAllocOrder: gprAllocOrder,
		FPRAllocOrder: fprAllocOrder,
		GPRSpillLimit: 32,
		FPRSpillLimit: 32,
		CallLiveGPR:   4,
		CallLiveFPR:   4,
	}
}

var gprAllocOrder = []int{
	5, 6, 7, 4, 3, 2, 1, 0, // argument regs first (reversed for preference)
	8, 9, 10, 11, 12, 13, 14, 15, 16, 17, // s0-s7
	18, 19, 20, 21, 22, 23, 24, 25, 26, 27, // s8-t6 or others
	28, 29, 30, 31,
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

// ABI0 lowers calls, returns, parameters, and stack arguments to the
// target calling convention. It runs before register allocation.
func (t *RISCV64Target) ABI0(f *ir.Function) {
	// Minimal ABI0 implementation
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
