package arch

import "github.com/ugurkorkmaz/qbe-go/ir"

// RegConfig describes the target's physical register files and policies used
// by the generic register allocator and spiller. Register IDs must fit in a
// uint64 bitmask.
type RegConfig struct {
	GPRMask uint64 // bitmask of allocatable general-purpose registers
	FPRMask uint64 // bitmask of allocatable floating-point registers

	CallerSaved uint64 // registers clobbered by calls
	CallArgs    uint64 // implicit argument registers at a call site
	CalleeSaved uint64 // registers preserved across calls

	GPRAllocOrder []int // GPR coloring preference, best first
	FPRAllocOrder []int // FPR coloring preference, best first

	GPRSpillLimit int // per-block GPR pressure limit before spilling
	FPRSpillLimit int // per-block FPR pressure limit before spilling
	CallLiveGPR   int // GPR values kept in callee-saved registers across calls
	CallLiveFPR   int // FPR values kept in callee-saved registers across calls
}

// SymbolDefiner is implemented by targets that need every symbol definition
// before code emission, for example to choose direct or GOT-based addressing.
// The pipeline calls DefineSymbol for all data objects and functions before
// emitting any of them. Targets that do not need a prepass may omit it.
type SymbolDefiner interface {
	DefineSymbol(name string, exported bool)
}

// Target represents an architecture-specific backend.
//
// Register IDs are target-specific and must fit in a uint64 bitmask. Registers
// describes the register files and allocation policies.
type Target interface {
	// Name is the CLI target name, for example "arm64_apple".
	Name() string
	// Registers describes the target's physical register configuration.
	Registers() RegConfig
	// RegName formats a register ID for assembly output.
	RegName(r int) string
	// Simplify applies target-specific peepholes before generic
	// optimization and register allocation.
	Simplify(f *ir.Function)
	// ABI0 lowers calls, returns, parameters, and stack arguments to the
	// target calling convention. It runs before register allocation.
	ABI0(f *ir.Function)
	// Emit writes assembly for one function. globals maps RSym indexes to
	// symbol names.
	Emit(f *ir.Function, globals []string) error
	// EmitData writes one global data object.
	EmitData(d *ir.Data)
}
