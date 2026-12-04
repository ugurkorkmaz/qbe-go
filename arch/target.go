package arch

import "github.com/ugurkorkmaz/qbe-go/ir"

// Target represents an architecture-specific backend.
//
// Register IDs are target-specific. GPR0/FPR0 give the first ID of each
// register file; NGPR/NFPR give the number of registers in each file.
type Target interface {
	// Name is the CLI target name, for example "arm64_apple".
	Name() string
	// GPR0 is the first general-purpose register ID.
	GPR0() int
	// NGPR is the number of general-purpose registers.
	NGPR() int
	// FPR0 is the first floating-point register ID.
	FPR0() int
	// NFPR is the number of floating-point registers.
	NFPR() int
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
