package builder

import (
	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// Builder appends blocks and instructions to a Function.
type Builder struct {
	Func *ir.Function // function being built
	cur  *ir.Block    // block currently receiving instructions
}

// NewBuilder creates a function with temp IDs 0..63 reserved.
// The backend uses those IDs as a safe placeholder range; user temporaries
// start at 64.
func NewBuilder(name string) *Builder {
	f := &ir.Function{Name: name, NTmp: 64, RetTy: -1}
	// Reserve the first 64 IDs for the builder's placeholder temporaries and
	// give typical functions enough spare capacity to avoid repeated slice
	// growth. Larger functions still grow normally.
	f.Temps = make([]ir.Temporary, 64, 112)
	for i := range f.Temps {
		f.Temps[i].Slot = -1
	}
	return &Builder{Func: f}
}

// Block creates a new block and makes it current. The first block becomes
// the function entry block.
func (b *Builder) Block(name string) *ir.Block {
	blk := &ir.Block{Name: name, Id: b.Func.NBlk}
	b.Func.NBlk++
	b.Func.Blocks = append(b.Func.Blocks, blk)
	if b.Func.Start == nil {
		b.Func.Start = blk
	}
	b.cur = blk
	return blk
}

// SetBlock changes the block that receives the next instruction.
func (b *Builder) SetBlock(blk *ir.Block) { b.cur = blk }

// CurBlock returns the block currently being emitted into.
func (b *Builder) CurBlock() *ir.Block { return b.cur }

// Tmp allocates a fresh SSA temporary.
func (b *Builder) Tmp(name string, cls ir.Class) ir.Ref {
	return b.Func.NewTmp(name, cls)
}

// Con returns a reference to a constant with the given bit pattern.
func (b *Builder) Con(val uint64) ir.Ref {
	return b.Func.GetCon(val)
}

// The helpers below create one temporary, emit the operation, and return the
// result reference. They are only convenience wrappers around Ins.
func (b *Builder) Add(cls ir.Class, l, r ir.Ref) ir.Ref {
	to := b.Tmp("", cls)
	b.Ins(ir.Oadd, cls, to, l, r, ir.Undef)
	return to
}

// Sub emits integer subtraction and returns the result temporary.
func (b *Builder) Sub(cls ir.Class, l, r ir.Ref) ir.Ref {
	to := b.Tmp("", cls)
	b.Ins(ir.Osub, cls, to, l, r, ir.Undef)
	return to
}

// Mul emits integer multiplication and returns the result temporary.
func (b *Builder) Mul(cls ir.Class, l, r ir.Ref) ir.Ref {
	to := b.Tmp("", cls)
	b.Ins(ir.Omul, cls, to, l, r, ir.Undef)
	return to
}

// Neg emits integer or floating-point negation and returns the result.
func (b *Builder) Neg(cls ir.Class, src ir.Ref) ir.Ref {
	to := b.Tmp("", cls)
	b.Ins(ir.Oneg, cls, to, src, ir.Undef, ir.Undef)
	return to
}

// Load emits a full-width load of class cls from addr.
func (b *Builder) Load(cls ir.Class, addr ir.Ref) ir.Ref {
	to := b.Tmp("", cls)
	b.Ins(ir.Oload, cls, to, addr, ir.Undef, ir.Undef)
	return to
}

// Narrow loads: SB/SH are sign-extending, UB/UH are zero-extending,
// SW/UW widen a 32-bit memory value to 64 bits. cls is the result class.
// LoadSB emits a sign-extending byte load and returns the result.
func (b *Builder) LoadSB(cls ir.Class, addr ir.Ref) ir.Ref {
	to := b.Tmp("", cls)
	b.Ins(ir.Oloadsb, cls, to, addr, ir.Undef, ir.Undef)
	return to
}

// LoadUB emits a zero-extending byte load and returns the result.
func (b *Builder) LoadUB(cls ir.Class, addr ir.Ref) ir.Ref {
	to := b.Tmp("", cls)
	b.Ins(ir.Oloadub, cls, to, addr, ir.Undef, ir.Undef)
	return to
}

// LoadSH emits a sign-extending halfword load and returns the result.
func (b *Builder) LoadSH(cls ir.Class, addr ir.Ref) ir.Ref {
	to := b.Tmp("", cls)
	b.Ins(ir.Oloadsh, cls, to, addr, ir.Undef, ir.Undef)
	return to
}

// LoadUH emits a zero-extending halfword load and returns the result.
func (b *Builder) LoadUH(cls ir.Class, addr ir.Ref) ir.Ref {
	to := b.Tmp("", cls)
	b.Ins(ir.Oloaduh, cls, to, addr, ir.Undef, ir.Undef)
	return to
}

// LoadSW emits a sign-extending 32-bit load widened to a long.
func (b *Builder) LoadSW(addr ir.Ref) ir.Ref {
	to := b.Tmp("", ir.Kl)
	b.Ins(ir.Oloadsw, ir.Kl, to, addr, ir.Undef, ir.Undef)
	return to
}

// LoadUW emits a zero-extending 32-bit load widened to a long.
func (b *Builder) LoadUW(addr ir.Ref) ir.Ref {
	to := b.Tmp("", ir.Kl)
	b.Ins(ir.Oloaduw, ir.Kl, to, addr, ir.Undef, ir.Undef)
	return to
}

// Extension helpers sign/zero-extend narrow integer values. The result
// class is given by the caller.
// ExtSB sign-extends a byte value to class cls.
func (b *Builder) ExtSB(cls ir.Class, src ir.Ref) ir.Ref {
	to := b.Tmp("", cls)
	b.Ins(ir.Oextsb, cls, to, src, ir.Undef, ir.Undef)
	return to
}

// ExtUB zero-extends a byte value to class cls.
func (b *Builder) ExtUB(cls ir.Class, src ir.Ref) ir.Ref {
	to := b.Tmp("", cls)
	b.Ins(ir.Oextub, cls, to, src, ir.Undef, ir.Undef)
	return to
}

// ExtSH sign-extends a halfword value to class cls.
func (b *Builder) ExtSH(cls ir.Class, src ir.Ref) ir.Ref {
	to := b.Tmp("", cls)
	b.Ins(ir.Oextsh, cls, to, src, ir.Undef, ir.Undef)
	return to
}

// ExtUH zero-extends a halfword value to class cls.
func (b *Builder) ExtUH(cls ir.Class, src ir.Ref) ir.Ref {
	to := b.Tmp("", cls)
	b.Ins(ir.Oextuh, cls, to, src, ir.Undef, ir.Undef)
	return to
}

// ExtSW sign-extends a 32-bit value to a long.
func (b *Builder) ExtSW(src ir.Ref) ir.Ref {
	to := b.Tmp("", ir.Kl)
	b.Ins(ir.Oextsw, ir.Kl, to, src, ir.Undef, ir.Undef)
	return to
}

// ExtUW zero-extends a 32-bit value to a long.
func (b *Builder) ExtUW(src ir.Ref) ir.Ref {
	to := b.Tmp("", ir.Kl)
	b.Ins(ir.Oextuw, ir.Kl, to, src, ir.Undef, ir.Undef)
	return to
}

// Copy emits a direct assignment. The backend coalesces copies when it can.
func (b *Builder) Copy(cls ir.Class, src ir.Ref) ir.Ref {
	to := b.Tmp("", cls)
	b.Ins(ir.Ocopy, cls, to, src, ir.Undef, ir.Undef)
	return to
}

// Compare emits a comparison and always returns a 32-bit integer result.
// cls describes the operands (for example Kw or Kl), not the result.
func (b *Builder) Compare(op ir.Opcode, cls ir.Class, l, r ir.Ref) ir.Ref {
	to := b.Tmp("", ir.Kw)
	b.Ins(op, cls, to, l, r, ir.Undef)
	return to
}

// Ins appends a raw instruction to the current block.
// Pass Undef for unused destinations or argument slots.
func (b *Builder) Ins(op ir.Opcode, cls ir.Class, to, arg1, arg2, arg3 ir.Ref) {
	b.cur.Ins = append(b.cur.Ins, ir.Instruction{
		Op:  op,
		Cls: cls,
		To:  to,
		Arg: [3]ir.Ref{arg1, arg2, arg3},
	})
}

// Jmp terminates the current block with an unconditional jump.
func (b *Builder) Jmp(target *ir.Block) {
	b.cur.Jmp = ir.Jump{Type: ir.Jjmp, Arg: ir.Undef}
	b.cur.S1 = target
	b.cur.S2 = nil
}

// Jnz branches to s1 when arg is nonzero, otherwise to s2.
func (b *Builder) Jnz(arg ir.Ref, s1, s2 *ir.Block) {
	b.cur.Jmp = ir.Jump{Type: ir.Jjnz, Arg: arg}
	b.cur.S1 = s1
	b.cur.S2 = s2
}

// Ret terminates the current block with a scalar return.
// Use RetVoid for a void function and RetAgg for an aggregate pointer return.
func (b *Builder) Ret(cls ir.Class, arg ir.Ref) {
	b.cur.S1 = nil
	b.cur.S2 = nil
	var jtype ir.JumpType
	switch cls {
	case ir.Kw:
		jtype = ir.Jretw
	case ir.Kl:
		jtype = ir.Jretl
	case ir.Ks:
		jtype = ir.Jrets
	case ir.Kd:
		jtype = ir.Jretd
	default:
		jtype = ir.Jretw
	}
	b.cur.Jmp = ir.Jump{Type: jtype, Arg: arg}
}

// RetVoid terminates the current block with a void return.
func (b *Builder) RetVoid() {
	b.cur.Jmp = ir.Jump{Type: ir.Jret, Arg: ir.Undef}
	b.cur.S1 = nil
	b.cur.S2 = nil
}

// RetAgg terminates the current block with an aggregate return. The
// argument is a pointer to the aggregate value in memory.
func (b *Builder) RetAgg(arg ir.Ref) {
	b.cur.Jmp = ir.Jump{Type: ir.Jretc, Arg: arg}
	b.cur.S1 = nil
	b.cur.S2 = nil
}

// Param declares a scalar function parameter. Parameters should be emitted
// in the entry block, in source order. Aggregate parameters use Oparc
// directly because their type index must be carried with the instruction.
func (b *Builder) Param(cls ir.Class, name string) ir.Ref {
	to := b.Tmp(name, cls)
	b.Ins(ir.Opar, cls, to, ir.Undef, ir.Undef, ir.Undef)
	return to
}

// Call emits the Oarg instructions followed by an Ocall and returns the
// result temporary.
//
// The builder has no source-level type information, so it infers argument
// classes from temp metadata or constant size. Float constants should be
// passed as typed temps or emitted with raw Ins(Oarg, Ks/Kd, ...).
func (b *Builder) Call(cls ir.Class, addr ir.Ref, args []ir.Ref) ir.Ref {
	for _, arg := range args {
		acls := ir.Kl // Default to 64-bit int
		if arg.Kind == ir.RTmp {
			acls = b.Func.Temps[arg.Val].Cls
		} else if arg.Kind == ir.RCon {
			val := b.Func.Constants[arg.Val].Val
			if val <= 0xFFFFFFFF {
				acls = ir.Kw
			}
		} else if arg.Kind == ir.RInt {
			// RInt is usually small
			acls = ir.Kw
		}
		b.Ins(ir.Oarg, acls, arg, ir.Undef, ir.Undef, ir.Undef)
	}
	to := b.Tmp("", cls)
	b.Ins(ir.Ocall, cls, to, addr, ir.Undef, ir.Undef)
	return to
}

// Build finalizes block order and predecessors. It does not run SSA
// construction; callers should run analysis.SSA or analysis.Prepare next.
func (b *Builder) Build() *ir.Function {
	analysis.FillRPO(b.Func)
	analysis.FillPreds(b.Func)
	return b.Func
}
