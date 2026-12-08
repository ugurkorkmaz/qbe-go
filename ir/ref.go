package ir

import "fmt"

// RefKind tells how the Val field of a Ref should be interpreted.
type RefKind uint8

const (
	// RTmp is an SSA temporary. Val is the index in Function.Temps.
	RTmp RefKind = 0
	// RCon is a constant. Val is the index in Function.Constants, not the
	// constant value itself.
	RCon RefKind = 1
	// RInt is a small immediate integer. Val stores a signed int32.
	RInt RefKind = 2
	// RType is a type-table index. It is used by aggregate args/params.
	RType RefKind = 3
	// RSlot is a spill-slot index. Slot 0 is the first slot below x29.
	RSlot RefKind = 4
	// RCall and RMem are kept for compatibility with older IR producers;
	// the current ARM64 pipeline emits explicit registers and frame refs.
	RCall RefKind = 5
	RMem  RefKind = 6
	// RReg is a physical register ID. GPRs are 0..31 and FPRs start at 32
	// in the ARM64 target; the target package defines the exact numbers.
	RReg RefKind = 7
	// RSym is a global symbol. Val indexes the globals list passed to Emit.
	// The text is resolved only at emission time.
	RSym RefKind = 8
	// RArg is an incoming stack argument. Val is a byte offset from the
	// first stack argument at the caller's entry SP.
	RArg RefKind = 9
	// RUndef means "no value". It is different from a constant with value
	// zero. This distinction is important for missing call arguments and
	// instructions that have no result.
	RUndef RefKind = 10
	// RFrame is an address inside the current frame. Val is the distance
	// below x29; the address is x29 - Val.
	RFrame RefKind = 11
)

// Ref is a small tagged reference to an IR value.
//
// Example:
//
//	Ref{Kind: RTmp, Val: 12}   // %12
//	Ref{Kind: RCon, Val: 0}    // f.Constants[0]
//	Ref{Kind: RReg, Val: 19}   // x19 on ARM64
//	Undef                      // no value
type Ref struct {
	Kind RefKind // interpretation of Val
	Val  uint32  // temporary index, constant index, register ID, or payload
}

// Undef is used for unused instruction arguments and instructions without a
// result.
var Undef = Ref{Kind: RUndef}

// IsUndef reports whether the reference means "no value".
func (r Ref) IsUndef() bool {
	return r.Kind == RUndef
}

// IsTmp reports whether the reference points to an SSA temporary.
func (r Ref) IsTmp() bool {
	return r.Kind == RTmp
}

// IsCon reports whether the reference points to the constant table.
func (r Ref) IsCon() bool {
	return r.Kind == RCon
}

// String formats a reference for diagnostics and IR dumps. The spelling is
// not QBE syntax for every kind; use Function.Dump for readable QBE-like IR.
func (r Ref) String() string {
	switch r.Kind {
	case RTmp:
		return fmt.Sprintf("%%%d", r.Val)
	case RCon:
		return fmt.Sprintf("c%d", r.Val)
	case RInt:
		return fmt.Sprintf("%d", int32(r.Val))
	case RType:
		return fmt.Sprintf("type%d", r.Val)
	case RSlot:
		return fmt.Sprintf("s%d", r.Val)
	case RReg:
		return fmt.Sprintf("r%d", r.Val)
	case RSym:
		return fmt.Sprintf("sym%d", r.Val)
	case RArg:
		return fmt.Sprintf("arg%d", r.Val)
	case RUndef:
		return "undef"
	case RFrame:
		return fmt.Sprintf("frame%d", r.Val)
	default:
		return fmt.Sprintf("r%d:%d", r.Kind, r.Val)
	}
}

// NewTmp creates a temporary reference by index. The index must already
// exist in Function.Temps; use Function.NewTmp to allocate a new one.
func NewTmp(id uint32) Ref {
	return Ref{Kind: RTmp, Val: id}
}

// NewCon creates a reference to a constant-table entry. The table belongs
// to the function; this helper is mainly useful for hand-built IR.
func NewCon(id uint32) Ref {
	return Ref{Kind: RCon, Val: id}
}

// NewSlot creates a spill-slot reference. On ARM64 the emitter turns it
// into an address below x29.
func NewSlot(id uint32) Ref {
	return Ref{Kind: RSlot, Val: id}
}

// NewInt creates a small immediate integer. It stores an int32, so use
// Builder.Con when a full 64-bit constant is needed.
func NewInt(val int32) Ref {
	return Ref{Kind: RInt, Val: uint32(val)}
}

// PhysicalReg creates a machine-register reference. The ARM64 target uses
// 0..31 for GPRs and 32..63 for FPRs.
func PhysicalReg(id int) Ref {
	return Ref{Kind: RReg, Val: uint32(id)}
}
