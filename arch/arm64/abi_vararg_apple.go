package arm64

import "github.com/ugurkorkmaz/qbe-go/ir"

// selvastartApple initializes Apple's pointer-sized va_list. All anonymous
// variadic arguments are passed on the stack, so the buffer only needs the
// address of the first stack argument.
func (t *ARM64Target) selvastartApple(f *ir.Function, ni *[]ir.Instruction, ins *ir.Instruction) {
	ap := ins.Arg[0]
	addr := f.NewTmp("vastart", ir.Kl)
	*ni = append(*ni, ir.Instruction{
		Op: ir.Ocopy, Cls: ir.Kl, To: addr,
		Arg: [3]ir.Ref{{Kind: ir.RArg, Val: uint32(f.VarargStackOffset)}, ir.Undef, ir.Undef},
	})
	*ni = append(*ni, ir.Instruction{
		Op: ir.Ostorel, Cls: ir.Kl,
		Arg: [3]ir.Ref{addr, ap, ir.Undef},
	})
}

// selvaargApple loads one variadic argument from the stack:
//
//	%p = [%vp]          // current vararg pointer
//	[%vp] = %p + 8      // advance to the next slot
//	%result = load %p   // read the value
//
// Every variadic slot is eight bytes, even for word/single values. The load
// class still selects the correct width.
func (t *ARM64Target) selvaargApple(f *ir.Function, ni *[]ir.Instruction, ins *ir.Instruction) {
	ap := ins.Arg[0]
	p := f.NewTmp("vaarg", ir.Kl)
	*ni = append(*ni, ir.Instruction{
		Op: ir.Oload, Cls: ir.Kl, To: p,
		Arg: [3]ir.Ref{ap, ir.Undef, ir.Undef},
	})
	next := f.NewTmp("vaarg", ir.Kl)
	*ni = append(*ni, ir.Instruction{
		Op: ir.Oadd, Cls: ir.Kl, To: next,
		Arg: [3]ir.Ref{p, ir.NewInt(8), ir.Undef},
	})
	*ni = append(*ni, ir.Instruction{
		Op: ir.Ostorel, Cls: ir.Kl,
		Arg: [3]ir.Ref{next, ap, ir.Undef},
	})
	*ni = append(*ni, ir.Instruction{
		Op: ir.Oload, Cls: ins.Cls, To: ins.To,
		Arg: [3]ir.Ref{p, ir.Undef, ir.Undef},
	})
}
