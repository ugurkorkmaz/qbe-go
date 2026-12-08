package ir

// Opcode identifies an IR operation.
type Opcode uint16

// Instruction is one three-address IR operation.
//
// To is the destination. Arg[0..2] are operands. Missing operands use Undef.
// Cls is the operation class: for example, Oadd with Kw is 32-bit integer
// addition, while Oadd with Kd is double addition.
//
// Example:
//
//	%c =w add %a, %b
//
// becomes Instruction{Op: Oadd, Cls: Kw, To: %c, Arg: {%a, %b, undef}}.
type Instruction struct {
	Op    Opcode   // operation
	Cls   Class    // operand/result class
	To    Ref      // destination, or Undef for a void operation
	Arg   [3]Ref   // operands; unused slots are Undef
	Debug DebugLoc // source location, or zero when unknown

	// FuseCmp is set before register allocation when this comparison has
	// exactly one use: the block's conditional branch. The emitter may then
	// lower it to a flag-setting compare + conditional branch instead of
	// materializing a 0/1 value.
	FuseCmp bool

	// Off is a byte offset folded into a load/store address.
	// For example, "add %p, 8; load %a" can become "load %a+8" by setting
	// Arg[0]=%p and Off=8. Non-memory instructions leave it at zero.
	Off int32

	// Line is the source line this instruction came from, or zero for
	// generated instructions. It is used only for debug line directives.
	Line uint32
}

// Phi is an SSA phi node. It selects one argument based on the predecessor
// edge that entered the block.
//
// For example, "%x =w phi @a %p, @b %q" means:
//   - if control came from block @a, use %p;
//   - if it came from block @b, use %q.
type Phi struct {
	To   Ref      // destination temporary
	Cls  Class    // value class
	Args []Ref    // one argument per predecessor edge
	Blks []*Block // predecessor block for each argument
}

// DebugLoc is a source location carried by QBE dbgfile/dbgloc directives.
type DebugLoc struct {
	File   uint32 // 1-based index into Function.DebugFiles, or zero
	Line   uint32 // source line, or zero
	Column uint32 // source column, or zero
}

// Jump is the terminator of a block.
type Jump struct {
	Type  JumpType // terminator kind
	Arg   Ref      // condition for Jjnz, return value for ret, or Undef
	Debug DebugLoc // source location of the terminator
}

// JumpType identifies a block terminator.
type JumpType uint8

const (
	Jxxx  JumpType = iota
	Jret           // void return
	Jretw          // return a word
	Jretl          // return a long
	Jrets          // return a single-precision float
	Jretd          // return a double
	Jretc          // return an aggregate through a pointer
	Jjmp           // unconditional jump (or fallthrough)
	Jjnz           // branch when Arg is nonzero
	Jhlt           // halt/trap
)

// Class returns the value class carried by a return jump. Non-return jumps
// report Kx ("no class").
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
