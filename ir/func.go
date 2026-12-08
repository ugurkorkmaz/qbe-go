package ir

// UseKind says where a temporary is used.
type UseKind uint8

const (
	Uxxx UseKind = iota
	UPhi         // used as a phi argument
	UIns         // used as an instruction argument
	UJmp         // used by a conditional jump
)

// Use is one entry in Temporary.Uses. It lets an optimization find the
// instruction or phi that consumes a value without rescanning the function.
type Use struct {
	Kind UseKind
	Bid  uint32       // block ID
	Ins  *Instruction // set when Kind == UIns
	Phi  *Phi         // set when Kind == UPhi
}

// Function represents one QBE function.
//
// Temps are indexed by Ref.Val for RTmp refs. Constants are indexed by
// Ref.Val for RCon refs. The first 64 temp IDs are reserved by the builder
// for physical-register placeholders, so user temporaries normally start at
// 64.
type Function struct {
	Name         string
	Exported     bool
	Section      string
	SectionFlags string
	Start        *Block
	Blocks       []*Block // reverse postorder after FillRPO
	DebugFiles   []string // dbgfile paths indexed by DebugLoc.File-1

	Temps     []Temporary
	Constants []Constant

	// Counters used while building and for allocating analysis arrays.
	NTmp uint32
	NCon uint32
	NBlk uint32

	// RetTy is an index into Types for an aggregate return, or -1 for a
	// scalar/void return. RetCls describes a scalar return class.
	RetTy   int
	RetCls  Class
	RetVoid bool
	Types   []Type

	// Physical callee-saved registers actually used; populated by the RA.
	CalleeSaved []int

	// FrameSize is the number of bytes needed below x29 for alloc
	// instructions. Spill slots are accounted for separately.
	FrameSize int

	// RetPtrSlot is the frame distance (below x29) of the saved sret
	// pointer for aggregate returns larger than 16 bytes. Zero means unset.
	RetPtrSlot int

	// Variadic marks a function with a trailing "...".
	Variadic bool
	// VarargStackOffset is the byte offset of the first anonymous stack
	// argument, relative to the first incoming stack argument.
	VarargStackOffset int
}

// Temporary is the metadata attached to one SSA value.
type Temporary struct {
	Name string
	Cls  Class
	Slot int    // spill slot index, or -1 when the value stays in a register
	Cost uint32 // rough spill cost; higher means more expensive to spill
	NDef uint32
	NUse uint32
	Def  *Instruction
	Uses []Use
}

// Constant stores a raw constant bit pattern. The interpretation (integer,
// float, double, or symbol address) comes from the instruction class/ref
// context, not from Constant itself.
type Constant struct {
	Kind uint8
	Val  uint64
}

// NewTmp allocates a new temporary and returns its RTmp reference.
func (f *Function) NewTmp(name string, cls Class) Ref {
	id := f.NTmp
	f.NTmp++
	f.Temps = append(f.Temps, Temporary{
		Name: name,
		Cls:  cls,
		Slot: -1,
	})
	return Ref{Kind: RTmp, Val: id}
}

// GetCon returns an existing constant entry for val, or appends a new one.
// Constants are deduplicated by their raw bit pattern; this is safe because
// the use site supplies the type/class.
func (f *Function) GetCon(val uint64) Ref {
	for i, c := range f.Constants {
		if c.Val == val {
			return Ref{Kind: RCon, Val: uint32(i)}
		}
	}
	id := f.NCon
	f.NCon++
	f.Constants = append(f.Constants, Constant{Val: val})
	return Ref{Kind: RCon, Val: id}
}
