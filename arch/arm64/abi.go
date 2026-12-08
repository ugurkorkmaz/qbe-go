package arm64

import (
	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// allocFrame reserves bytes at the bottom of the fixed frame and returns the
// distance from x29 to the start of the block. The block address is
// x29 - returned distance. Frame growth is downward, so callers can allocate
// several non-overlapping blobs.
func (t *ARM64Target) allocFrame(f *ir.Function, size int, align int) int {
	if align < 1 {
		align = 1
	}
	if align > 16 {
		align = 16
	}
	base := alignUpInt(f.FrameSize, align)
	f.FrameSize = base + size
	return f.FrameSize
}

// selret lowers return terminators.
//
// Scalar returns copy the value to x0 or v0. Aggregate returns either:
//   - copy the aggregate fields into x0../v0.., or
//   - for large aggregates, copy the value to the saved sret pointer (x8).
//
// After lowering, every return is a plain Jjmp and emitJump writes the
// epilogue.
func (t *ARM64Target) selret(b *ir.Block, f *ir.Function) {
	if b.Jmp.Type == ir.Jjmp {
		return
	}

	if b.Jmp.Type == ir.Jretc {
		ty := &f.Types[f.RetTy]
		cr := t.classifyReturn(ty, f)
		ptr := b.Jmp.Arg
		if cr.class&cptr != 0 {
			rp := f.NewTmp("retptr", ir.Kl)
			b.Ins = append(b.Ins, ir.Instruction{
				Op: ir.Oload, Cls: ir.Kl, To: rp,
				Arg: [3]ir.Ref{{Kind: ir.RFrame, Val: uint32(f.RetPtrSlot)}, ir.Undef, ir.Undef},
			})
			b.Ins = append(b.Ins, ir.Instruction{
				Op: ir.Oblit, Cls: ir.Kx,
				Arg: [3]ir.Ref{ptr, rp, ir.NewInt(int32(ty.Size))},
			})
			b.Ins = append(b.Ins, ir.Instruction{
				Op: ir.Ocopy, Cls: ir.Kl, To: ir.PhysicalReg(X0),
				Arg: [3]ir.Ref{rp, ir.Undef, ir.Undef},
			})
		} else {
			for n := uint8(0); n < cr.nreg; n++ {
				off := chunkOffset(&cr, n)
				addr := f.NewTmp("ret", ir.Kl)
				b.Ins = append(b.Ins, ir.Instruction{
					Op: ir.Oadd, Cls: ir.Kl, To: addr,
					Arg: [3]ir.Ref{ptr, ir.NewInt(int32(off)), ir.Undef},
				})
				b.Ins = append(b.Ins, ir.Instruction{
					Op: ir.Oload, Cls: cr.cls[n], To: ir.PhysicalReg(cr.reg[n]),
					Arg: [3]ir.Ref{addr, ir.Undef, ir.Undef},
				})
			}
		}
		b.Jmp.Type = ir.Jjmp
		b.Jmp.Arg = ir.Undef
		return
	}

	if b.Jmp.Type == ir.Jretw || b.Jmp.Type == ir.Jretl || b.Jmp.Type == ir.Jrets || b.Jmp.Type == ir.Jretd {
		targetReg := X0
		if b.Jmp.Type == ir.Jrets || b.Jmp.Type == ir.Jretd {
			targetReg = V0
		}
		b.Ins = append(b.Ins, ir.Instruction{
			Op:  ir.Ocopy,
			Cls: b.Jmp.Type.Class(),
			To:  ir.PhysicalReg(targetReg),
			Arg: [3]ir.Ref{b.Jmp.Arg, ir.Undef, ir.Undef},
		})
		b.Jmp.Type = ir.Jjmp
		b.Jmp.Arg = ir.Undef
	}
}

// markFusion records which comparisons can be emitted as flag-setting
// compares right before a conditional branch. This must happen before
// register allocation, while the original temporary IDs and use counts are
// still available.
func (t *ARM64Target) markFusion(f *ir.Function) {
	for _, b := range f.Blocks {
		for i := range b.Ins {
			ins := &b.Ins[i]
			ins.FuseCmp = false
			if !isComparison(ins.Op) || !ins.To.IsTmp() {
				continue
			}
			if b.Jmp.Type != ir.Jjnz || b.Jmp.Arg != ins.To {
				continue
			}
			if i != len(b.Ins)-1 {
				continue
			}
			if int(ins.To.Val) >= len(f.Temps) {
				continue
			}
			tmp := f.Temps[ins.To.Val]
			if tmp.NUse != 1 || tmp.Slot != -1 {
				continue
			}
			ins.FuseCmp = true
		}
	}
}

// ABI0 is the main architecture-specific lowering pass.
//
// It must run after spilling but before register allocation. At this point
// high-level Opar/Oarg values still have temporary IDs, which is exactly what
// the classifier needs to assign registers in source order.
// ABI0 lowers parameters, calls, returns, aggregates, variadics, env, and
// TLS to the selected ARM64 calling convention.
func (t *ARM64Target) ABI0(f *ir.Function) {
	t.markFusion(f)
	t.setupRetPtr(f)
	t.varargSaveDist = 0
	t.varargGP = 0
	t.varargFP = 0
	if f.Start != nil {
		ngp, nfp := t.selpar(f, f.Start)
		if f.Variadic && !t.Apple {
			t.varargGP, t.varargFP = ngp, nfp
			t.prepareVarargSave(f)
		}
	}
	for _, b := range f.Blocks {
		t.selret(b, f)

		// selret may have appended instructions, but b.Ins is stable from here
		// on: lowering writes to lowerIns and only replaces b.Ins at the end.
		lowerIns := make([]ir.Instruction, 0, len(b.Ins))
		for i := 0; i < len(b.Ins); i++ {
			ins := b.Ins[i]
			if isArgOp(ins.Op) {
				continue
			}
			switch ins.Op {
			case ir.Ocall:
				// Arguments precede the call in program order. Collect them
				// backwards, skipping non-argument instructions, then restore
				// their source order for classification.
				var args []ir.Instruction
				for j := i - 1; j >= 0; j-- {
					if isArgOp(b.Ins[j].Op) {
						args = append(args, b.Ins[j])
					} else if b.Ins[j].Op == ir.Ocall {
						break
					}
				}
				for l, r := 0, len(args)-1; l < r; l, r = l+1, r-1 {
					args[l], args[r] = args[r], args[l]
				}
				t.selcall(f, &lowerIns, args, &ins)
			case ir.Ovastart:
				t.selvastart(f, &lowerIns, &ins)
			case ir.Ovaarg:
				t.selvaarg(f, &lowerIns, &ins)
			default:
				lowerIns = append(lowerIns, ins)
			}
		}
		b.Ins = lowerIns
	}

	// ABI lowering replaces parameters, calls, returns, and stack arguments.
	// Register allocation consumes this liveness information directly.
	analysis.Liveness(f)
}

// setupRetPtr saves the hidden sret pointer (x8) into a frame slot for
// functions returning aggregates larger than 16 bytes. The slot is read at
// every return. Saving it early is important because x8 is caller-saved and
// may be clobbered by calls or TLS access.
func (t *ARM64Target) setupRetPtr(f *ir.Function) {
	if f.RetTy < 0 || f.RetTy >= len(f.Types) || f.Start == nil {
		return
	}
	cr := t.classifyReturn(&f.Types[f.RetTy], f)
	if cr.class&cptr == 0 {
		return
	}
	dist := t.allocFrame(f, 8, 8)
	f.RetPtrSlot = dist
	store := ir.Instruction{
		Op: ir.Ostorel, Cls: ir.Kl,
		Arg: [3]ir.Ref{ir.PhysicalReg(X8), {Kind: ir.RFrame, Val: uint32(dist)}, ir.Undef},
	}
	f.Start.Ins = append([]ir.Instruction{store}, f.Start.Ins...)
}

// selpar lowers function parameters.
//
// Register parameters become copies from their physical register. Stack
// parameters are loaded from RArg. Aggregate parameters are different:
//
//   - by-reference aggregates keep the incoming pointer;
//   - small aggregates are copied into a frame blob, and the parameter
//     temporary becomes the blob address;
//   - stack aggregates are addressed directly at their RArg location.
//
// The resulting parameter temporaries are normal pointers in the IL.
func (t *ARM64Target) selpar(f *ir.Function, b *ir.Block) (ngp, nfp int) {
	var newIns []ir.Instruction

	gp := paramGPR
	fp := paramFPR
	stkOff := 0

	for i := 0; i < len(b.Ins); i++ {
		ins := b.Ins[i]
		if ins.Op == ir.Opare {
			newIns = append(newIns, ir.Instruction{
				Op: ir.Ocopy, Cls: ir.Kl, To: ins.To,
				Arg: [3]ir.Ref{ir.PhysicalReg(X9), ir.Undef, ir.Undef},
			})
			continue
		}
		if ins.Op != ir.Opar && ins.Op != ir.Oparc {
			newIns = append(newIns, ins)
			continue
		}

		c, ngp, nfp, nstk := t.classifyIns(&ins, gp, fp, stkOff, f)
		gp, fp, stkOff = ngp, nfp, nstk

		if ins.Op == ir.Opar {
			if c.class&cstk != 0 {
				newIns = append(newIns, ir.Instruction{
					Op: ir.Oload, Cls: ins.Cls, To: ins.To,
					Arg: [3]ir.Ref{{Kind: ir.RArg, Val: uint32(c.stkOff)}, ir.Undef, ir.Undef},
				})
			} else {
				newIns = append(newIns, ir.Instruction{
					Op: ir.Ocopy, Cls: ins.Cls, To: ins.To,
					Arg: [3]ir.Ref{ir.PhysicalReg(c.reg[0]), ir.Undef, ir.Undef},
				})
			}
			continue
		}

		if c.class&cptr != 0 {
			if c.class&cstk != 0 {
				newIns = append(newIns, ir.Instruction{
					Op: ir.Oload, Cls: ir.Kl, To: ins.To,
					Arg: [3]ir.Ref{{Kind: ir.RArg, Val: uint32(c.stkOff)}, ir.Undef, ir.Undef},
				})
			} else {
				newIns = append(newIns, ir.Instruction{
					Op: ir.Ocopy, Cls: ir.Kl, To: ins.To,
					Arg: [3]ir.Ref{ir.PhysicalReg(c.reg[0]), ir.Undef, ir.Undef},
				})
			}
			continue
		}

		var addr ir.Ref
		if c.class&cstk != 0 {
			addr = ir.Ref{Kind: ir.RArg, Val: uint32(c.stkOff)}
		} else {
			dist := t.allocFrame(f, int(c.size), int(c.align))
			addr = ir.Ref{Kind: ir.RFrame, Val: uint32(dist)}
			for n := uint8(0); n < c.nreg; n++ {
				off := chunkOffset(&c, n)
				newIns = append(newIns, ir.Instruction{
					Op: storeOpForClass(c.cls[n]), Cls: c.cls[n],
					Arg: [3]ir.Ref{
						ir.PhysicalReg(c.reg[n]),
						{Kind: ir.RFrame, Val: uint32(dist - int(off))},
						ir.Undef,
					},
				})
			}
		}
		newIns = append(newIns, ir.Instruction{
			Op: ir.Ocopy, Cls: ir.Kl, To: ins.To,
			Arg: [3]ir.Ref{addr, ir.Undef, ir.Undef},
		})
	}
	if f.Variadic {
		f.VarargStackOffset = alignUpInt(stkOff, 8)
	}
	b.Ins = newIns
	return 8 - len(gp), 8 - len(fp)
}

// selvastart initializes the target va_list. Platform-specific layouts live
// in the abi_vararg_* files.
func (t *ARM64Target) selvastart(f *ir.Function, ni *[]ir.Instruction, ins *ir.Instruction) {
	if t.Apple {
		t.selvastartApple(f, ni, ins)
		return
	}
	t.selvastartELF(f, ni, ins)
}

// selvaarg loads one variadic argument using the target va_list layout.
func (t *ARM64Target) selvaarg(f *ir.Function, ni *[]ir.Instruction, ins *ir.Instruction) {
	if t.Apple {
		t.selvaargApple(f, ni, ins)
		return
	}
	t.selvaargELF(f, ni, ins)
}

// selcall lowers one call group.
//
// The steps are:
//  1. classify all Oarg/Oargc values in source order;
//  2. reserve outgoing stack space;
//  3. load aggregate fields into registers or copy aggregates to the stack;
//  4. handle an aggregate return blob and the hidden x8 pointer;
//  5. emit the call;
//  6. copy the scalar return value or build the aggregate result pointer;
//  7. release outgoing stack space.
//
// Apple passes anonymous variadic arguments on the stack. AAPCS64 passes
// them through normal argument classification, and the callee's va_list
// chooses between saved registers and the stack at vaarg time.
func (t *ARM64Target) selcall(f *ir.Function, ni *[]ir.Instruction, args []ir.Instruction, call *ir.Instruction) {
	cargs := make([]arm64Class, len(args))
	gp := paramGPR
	fp := paramFPR
	stk := 0
	variadic := false

	for i := range args {
		if args[i].Op == ir.Oargv {
			variadic = true
			continue
		}
		if args[i].Op == ir.Oarge {
			continue
		}
		if variadic && t.Apple {
			c := arm64Class{class: cstk, size: 8, align: 8, cls: [4]ir.Class{args[i].Cls}}
			c.stkOff = alignUpInt(stk, 8)
			stk = c.stkOff + 8
			cargs[i] = c
			continue
		}
		cargs[i], gp, fp, stk = t.classifyIns(&args[i], gp, fp, stk, f)
	}
	stk = (stk + 15) &^ 15

	if stk > 0 {
		*ni = append(*ni, ir.Instruction{
			Op: ir.Osub, Cls: ir.Kl, To: ir.PhysicalReg(SP),
			Arg: [3]ir.Ref{ir.PhysicalReg(SP), ir.NewInt(int32(stk)), ir.Undef},
		})
	}

	for i := range args {
		if args[i].Op == ir.Oargv {
			continue
		}
		if args[i].Op == ir.Oarge {
			*ni = append(*ni, ir.Instruction{
				Op: ir.Ocopy, Cls: ir.Kl, To: ir.PhysicalReg(X9),
				Arg: [3]ir.Ref{args[i].Arg[0], ir.Undef, ir.Undef},
			})
			continue
		}
		c := &cargs[i]
		if args[i].Op == ir.Oarg {
			if c.class&cstk != 0 {
				addr := f.NewTmp("abis", ir.Kl)
				*ni = append(*ni, ir.Instruction{
					Op: ir.Oadd, Cls: ir.Kl, To: addr,
					Arg: [3]ir.Ref{ir.PhysicalReg(SP), ir.NewInt(int32(c.stkOff)), ir.Undef},
				})
				*ni = append(*ni, ir.Instruction{
					Op: storeOpForClass(args[i].Cls), Cls: args[i].Cls,
					Arg: [3]ir.Ref{args[i].Arg[0], addr, ir.Undef},
				})
			} else {
				*ni = append(*ni, ir.Instruction{
					Op: ir.Ocopy, Cls: args[i].Cls, To: ir.PhysicalReg(c.reg[0]),
					Arg: [3]ir.Ref{args[i].Arg[0], ir.Undef, ir.Undef},
				})
			}
			continue
		}

		value := args[i].Arg[1]
		if c.class&cptr != 0 {
			if c.class&cstk != 0 {
				addr := f.NewTmp("abis", ir.Kl)
				*ni = append(*ni, ir.Instruction{
					Op: ir.Oadd, Cls: ir.Kl, To: addr,
					Arg: [3]ir.Ref{ir.PhysicalReg(SP), ir.NewInt(int32(c.stkOff)), ir.Undef},
				})
				*ni = append(*ni, ir.Instruction{
					Op: ir.Ostorel, Cls: ir.Kl,
					Arg: [3]ir.Ref{value, addr, ir.Undef},
				})
			} else {
				*ni = append(*ni, ir.Instruction{
					Op: ir.Ocopy, Cls: ir.Kl, To: ir.PhysicalReg(c.reg[0]),
					Arg: [3]ir.Ref{value, ir.Undef, ir.Undef},
				})
			}
			continue
		}

		if c.class&cstk != 0 {
			addr := f.NewTmp("abis", ir.Kl)
			*ni = append(*ni, ir.Instruction{
				Op: ir.Oadd, Cls: ir.Kl, To: addr,
				Arg: [3]ir.Ref{ir.PhysicalReg(SP), ir.NewInt(int32(c.stkOff)), ir.Undef},
			})
			*ni = append(*ni, ir.Instruction{
				Op: ir.Oblit, Cls: ir.Kx,
				Arg: [3]ir.Ref{value, addr, ir.NewInt(int32(c.size))},
			})
			continue
		}

		for n := uint8(0); n < c.nreg; n++ {
			off := chunkOffset(c, n)
			addr := f.NewTmp("abis", ir.Kl)
			*ni = append(*ni, ir.Instruction{
				Op: ir.Oadd, Cls: ir.Kl, To: addr,
				Arg: [3]ir.Ref{value, ir.NewInt(int32(off)), ir.Undef},
			})
			*ni = append(*ni, ir.Instruction{
				Op: ir.Oload, Cls: c.cls[n], To: ir.PhysicalReg(c.reg[n]),
				Arg: [3]ir.Ref{addr, ir.Undef, ir.Undef},
			})
		}
	}

	aggTy := -1
	if call.Arg[1].Kind == ir.RType {
		aggTy = int(call.Arg[1].Val)
	}
	originalTo := call.To

	if aggTy >= 0 {
		ty := &f.Types[aggTy]
		cr := t.classifyReturn(ty, f)
		size := cr.size
		if cr.class&cptr != 0 {
			size = ty.Size
		}
		dist := t.allocFrame(f, int(size), int(cr.align))
		if cr.class&cptr != 0 {
			*ni = append(*ni, ir.Instruction{
				Op: ir.Ocopy, Cls: ir.Kl, To: ir.PhysicalReg(X8),
				Arg: [3]ir.Ref{{Kind: ir.RFrame, Val: uint32(dist)}, ir.Undef, ir.Undef},
			})
		}
		call.To = ir.Undef
		call.Arg[1] = ir.Undef
		call.Cls = ir.Kx
		*ni = append(*ni, *call)
		if stk > 0 {
			*ni = append(*ni, ir.Instruction{
				Op: ir.Oadd, Cls: ir.Kl, To: ir.PhysicalReg(SP),
				Arg: [3]ir.Ref{ir.PhysicalReg(SP), ir.NewInt(int32(stk)), ir.Undef},
			})
		}
		if cr.class&cptr == 0 {
			for n := uint8(0); n < cr.nreg; n++ {
				off := chunkOffset(&cr, n)
				*ni = append(*ni, ir.Instruction{
					Op: storeOpForClass(cr.cls[n]), Cls: cr.cls[n],
					Arg: [3]ir.Ref{
						ir.PhysicalReg(cr.reg[n]),
						{Kind: ir.RFrame, Val: uint32(dist - int(off))},
						ir.Undef,
					},
				})
			}
		}
		if !originalTo.IsUndef() {
			*ni = append(*ni, ir.Instruction{
				Op: ir.Ocopy, Cls: ir.Kl, To: originalTo,
				Arg: [3]ir.Ref{{Kind: ir.RFrame, Val: uint32(dist)}, ir.Undef, ir.Undef},
			})
		}
		return
	}

	*ni = append(*ni, *call)
	if stk > 0 {
		*ni = append(*ni, ir.Instruction{
			Op: ir.Oadd, Cls: ir.Kl, To: ir.PhysicalReg(SP),
			Arg: [3]ir.Ref{ir.PhysicalReg(SP), ir.NewInt(int32(stk)), ir.Undef},
		})
	}
	if !call.To.IsUndef() {
		retReg := X0
		if call.Cls.IsFloat() {
			retReg = V0
		}
		*ni = append(*ni, ir.Instruction{
			Op: ir.Ocopy, Cls: call.Cls, To: call.To,
			Arg: [3]ir.Ref{ir.PhysicalReg(retReg), ir.Undef, ir.Undef},
		})
	}
}

// isArgOp reports whether op is a call-argument marker consumed by ABI0.
func isArgOp(op ir.Opcode) bool {
	return op == ir.Oarg || op == ir.Oargc || op == ir.Oarge || op == ir.Oargv
}
