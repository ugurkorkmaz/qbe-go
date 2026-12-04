package ir

// Opcode represents a QBE IR operation
type Opcode uint16

// Instruction represents a single IR instruction
type Instruction struct {
	Op  Opcode
	Cls Class
	To  Ref
	Arg [3]Ref

	// FuseCmp is a target hint: this comparison's only use is the block's
	// conditional branch, so it can be emitted as a flag-setting compare
	// immediately before the branch.
	FuseCmp bool
}

// Phi node represents an SSA Phi function
type Phi struct {
	To   Ref
	Cls  Class
	Args []Ref
	Blks []*Block
}

// Jump represents the control flow at the end of a block
type Jump struct {
	Type JumpType
	Arg  Ref
}

type JumpType uint8

const (
	Jxxx JumpType = iota
	Jret          // void return
	Jretw
	Jretl
	Jrets
	Jretd
	Jretc
	Jjmp
	Jjnz
)

func (t JumpType) Class() Class {
	switch t {
	case Jretw:
		return Kw
	case Jretl:
		return Kl
	case Jrets:
		return Ks
	case Jretd:
		return Kd
	default:
		return Kx
	}
}
