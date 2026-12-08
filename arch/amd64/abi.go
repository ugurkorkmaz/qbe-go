package amd64

import "github.com/ugurkorkmaz/qbe-go/ir"

// ABI0 lowers scalar parameters and calls to the System V calling convention.
func (t *AMD64Target) ABI0(f *ir.Function) {
	t.err = nil
	if f.Start != nil {
		t.lowerParams(f, f.Start)
	}
	for _, b := range f.Blocks {
		t.lowerCalls(f, b)
	}
}

func (t *AMD64Target) lowerParams(f *ir.Function, b *ir.Block) {
	gp, fp, stack := 0, 0, 0
	out := make([]ir.Instruction, 0, len(b.Ins))
	for _, ins := range b.Ins {
		switch ins.Op {
		case ir.Opar:
			if ins.Cls.IsFloat() {
				if fp < len(sysvFPR) {
					out = append(out, ir.Instruction{
						Op: ir.Ocopy, Cls: ins.Cls, To: ins.To,
						Arg: [3]ir.Ref{ir.PhysicalReg(sysvFPR[fp]), ir.Undef, ir.Undef},
					})
					fp++
				} else {
					out = append(out, ir.Instruction{
						Op: ir.Oload, Cls: ins.Cls, To: ins.To,
						Arg: [3]ir.Ref{{Kind: ir.RArg, Val: uint32(stack)}, ir.Undef, ir.Undef},
					})
					stack += 8
				}
			} else {
				if gp < len(sysvGPR) {
					out = append(out, ir.Instruction{
						Op: ir.Ocopy, Cls: ins.Cls, To: ins.To,
						Arg: [3]ir.Ref{ir.PhysicalReg(sysvGPR[gp]), ir.Undef, ir.Undef},
					})
					gp++
				} else {
					out = append(out, ir.Instruction{
						Op: ir.Oload, Cls: ins.Cls, To: ins.To,
						Arg: [3]ir.Ref{{Kind: ir.RArg, Val: uint32(stack)}, ir.Undef, ir.Undef},
					})
					stack += 8
				}
			}
		case ir.Oparc, ir.Opare:
			t.fail("amd64: aggregate and env parameters are not supported")
			out = append(out, ins)
		default:
			out = append(out, ins)
		}
	}
	b.Ins = out
}

func (t *AMD64Target) lowerCalls(f *ir.Function, b *ir.Block) {
	out := make([]ir.Instruction, 0, len(b.Ins))
	var args []ir.Instruction
	for _, ins := range b.Ins {
		switch ins.Op {
		case ir.Oarg:
			args = append(args, ins)
			continue
		case ir.Oargc, ir.Oarge, ir.Oargv:
			t.fail("amd64: aggregate, env, and variadic calls are not supported")
			out = append(out, ins)
			continue
		case ir.Ocall:
			if ins.Arg[1].Kind == ir.RType {
				t.fail("amd64: aggregate call results are not supported")
			}
			gp, fp := 0, 0
			var moves, stackArgs []ir.Instruction
			for _, arg := range args {
				if arg.Cls.IsFloat() {
					if fp < len(sysvFPR) {
						moves = append(moves, ir.Instruction{
							Op: ir.Ocopy, Cls: arg.Cls,
							To:  ir.PhysicalReg(sysvFPR[fp]),
							Arg: [3]ir.Ref{arg.Arg[0], ir.Undef, ir.Undef},
						})
						fp++
					} else {
						stackArgs = append(stackArgs, arg)
					}
				} else {
					if gp < len(sysvGPR) {
						moves = append(moves, ir.Instruction{
							Op: ir.Ocopy, Cls: arg.Cls,
							To:  ir.PhysicalReg(sysvGPR[gp]),
							Arg: [3]ir.Ref{arg.Arg[0], ir.Undef, ir.Undef},
						})
						gp++
					} else {
						stackArgs = append(stackArgs, arg)
					}
				}
			}
			stackBytes := (len(stackArgs)*8 + 15) &^ 15
			if stackBytes > 0 {
				out = append(out, ir.Instruction{
					Op: ir.Osub, Cls: ir.Kl, To: ir.PhysicalReg(RSP),
					Arg: [3]ir.Ref{ir.PhysicalReg(RSP), ir.NewInt(int32(stackBytes)), ir.Undef},
				})
				for i, arg := range stackArgs {
					out = append(out, ir.Instruction{
						Op: storeOp(arg.Cls), Cls: arg.Cls,
						Arg: [3]ir.Ref{arg.Arg[0], ir.PhysicalReg(RSP), ir.Undef},
						Off: int32(i * 8),
					})
				}
			}
			out = append(out, moves...)
			args = nil
			to := ins.To
			ins.To = ir.Undef
			out = append(out, ins)
			if stackBytes > 0 {
				out = append(out, ir.Instruction{
					Op: ir.Oadd, Cls: ir.Kl, To: ir.PhysicalReg(RSP),
					Arg: [3]ir.Ref{ir.PhysicalReg(RSP), ir.NewInt(int32(stackBytes)), ir.Undef},
				})
			}
			if to != ir.Undef {
				retReg := RAX
				if ins.Cls.IsFloat() {
					retReg = XMM0
				}
				out = append(out, ir.Instruction{
					Op: ir.Ocopy, Cls: ins.Cls, To: to,
					Arg: [3]ir.Ref{ir.PhysicalReg(retReg), ir.Undef, ir.Undef},
				})
			}
		default:
			out = append(out, ins)
		}
	}
	b.Ins = out
}

func storeOp(cls ir.Class) ir.Opcode {
	switch cls {
	case ir.Kw:
		return ir.Ostorew
	case ir.Kl:
		return ir.Ostorel
	case ir.Ks:
		return ir.Ostores
	case ir.Kd:
		return ir.Ostored
	default:
		return ir.Ostorel
	}
}
