package arm64

import (
	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// isfloatv reports whether every leaf field of an aggregate is a float or
// double of the same class. Such a type is a Homogeneous Floating-point
// Aggregate (HFA), for example {s,s,s} or {d,d}.
func (t *ARM64Target) isfloatv(ty *ir.Type, cls *ir.Class, f *ir.Function) bool {
	for _, fld := range ty.Fields {
		if fld.Type == ir.FEnd {
			break
		}
		switch fld.Type {
		case ir.Fs:
			if *cls == ir.Kd {
				return false
			}
			*cls = ir.Ks
		case ir.Fd:
			if *cls == ir.Ks {
				return false
			}
			*cls = ir.Kd
		case ir.FTyp:
			if !t.isfloatv(&f.Types[fld.Len], cls, f) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// arm64Class is the ABI classification of one value.
//
// Examples:
//
//	Kw             -> one GPR, class Kw
//	{s,s,s}        -> HFA, three FPRs, class Ks
//	{w,d}          -> 16-byte non-HFA, two GPRs
//	{b 17}         -> Cptr, one GPR holding an address
//	stack argument -> Cstk, with stkOff set
//
// reg[] holds assigned register IDs, cls[] holds their value classes, and
// size/align describe the stack or frame blob.
type arm64Class struct {
	class   uint8
	ishfa   bool
	hfaBase ir.Class
	hfaSize uint32
	size    uint64
	align   uint
	nreg    uint8
	ngp     uint8
	nfp     uint8
	reg     [4]int
	cls     [4]ir.Class
	ty      *ir.Type
	stkOff  int
}

const (
	Cstk = 1 // pass on the stack
	Cptr = 2 // replaced by a pointer
)

func alignUp(v uint64, a uint) uint64 {
	if a <= 1 {
		return v
	}
	return (v + uint64(a) - 1) &^ (uint64(a) - 1)
}

func alignUpInt(v, a int) int {
	if a <= 1 {
		return v
	}
	return (v + a - 1) &^ (a - 1)
}

// classifyAggregate applies the AAPCS64 aggregate rules.
//
// Order matters:
//  1. HFA first. An HFA may be larger than 16 bytes (three doubles).
//  2. Dark/zero-sized or >16-byte non-HFA values are passed by reference.
//  3. Other small values use ceil(size/8) GPRs.
//
// Examples:
//
//	{d,d,d}  -> HFA, 3 FPRs
//	{w,d}    -> 2 GPRs
//	{b 17}   -> one pointer/GPR in Cptr mode
func (t *ARM64Target) classifyAggregate(ty *ir.Type, f *ir.Function) arm64Class {
	c := arm64Class{ty: ty, align: 8}
	if ty.Align > 8 {
		c.align = ty.Align
	}
	sz := (ty.Size + 7) &^ 7
	c.size = sz
	c.hfaBase = ir.Kx
	hfa := !ty.IsDark && t.isfloatv(ty, &c.hfaBase, f)
	baseSize := uint64(4)
	if c.hfaBase == ir.Kd {
		baseSize = 8
	}
	if hfa {
		count := ty.Size / baseSize
		if count == 0 || count > 4 {
			hfa = false
		} else {
			c.ishfa = true
			c.hfaSize = uint32(count)
			c.nfp = uint8(count)
			c.nreg = uint8(count)
			for n := uint32(0); n < c.hfaSize; n++ {
				c.cls[n] = c.hfaBase
			}
			return c
		}
	}

	if ty.IsDark || sz > 16 || sz == 0 {
		c.class = Cptr
		c.size = 8
		c.ngp = 1
		c.nreg = 1
		c.cls[0] = ir.Kl
		c.align = 8
		return c
	}

	c.ngp = uint8(sz / 8)
	c.nreg = c.ngp
	for n := range c.cls {
		c.cls[n] = ir.Kl
	}
	return c
}

// classifyReturn assigns return locations.
// HFA/non-HFA small values use v0.../x0...; large values use the sret
// register x8 and return no value registers.
func (t *ARM64Target) classifyReturn(ty *ir.Type, f *ir.Function) arm64Class {
	c := t.classifyAggregate(ty, f)
	if c.class&Cptr != 0 {
		c.ngp = 0
		c.nreg = 0
		return c
	}
	if c.ishfa {
		for n := uint8(0); n < c.nreg; n++ {
			c.reg[n] = paramFPR[n]
			c.cls[n] = c.hfaBase
		}
	} else {
		for n := uint8(0); n < c.nreg; n++ {
			c.reg[n] = paramGPR[n]
			c.cls[n] = ir.Kl
		}
	}
	return c
}

// classifyIns assigns one argument or parameter.
//
// gp/fp are the remaining GPR/FPR lists. stk is the next free stack offset.
// The function returns the updated lists and offset so the caller can process
// arguments in source order.
//
// Apple detail: a scalar word/float uses a 4-byte stack slot, while long,
// double, and aggregate values use 8-byte slots. This matches clang.
func (t *ARM64Target) classifyIns(ins *ir.Instruction, gp, fp []int, stk int, f *ir.Function) (arm64Class, []int, []int, int) {
	c := arm64Class{align: 8, size: 8}

	if ins.Op == ir.Opar || ins.Op == ir.Oarg {
		c.nreg = 1
		c.cls[0] = ins.Cls
		c.size = 8
		if t.Apple && !ins.Cls.IsWide() {
			c.size = 4
		}
		c.align = uint(c.size)
		if ins.Cls.IsFloat() {
			if len(fp) > 0 {
				c.reg[0] = fp[0]
				c.nfp = 1
				fp = fp[1:]
			} else {
				c.class |= Cstk
				c.stkOff = alignUpInt(stk, int(c.align))
				stk = c.stkOff + int(c.size)
			}
		} else {
			if len(gp) > 0 {
				c.reg[0] = gp[0]
				c.ngp = 1
				gp = gp[1:]
			} else {
				c.class |= Cstk
				c.stkOff = alignUpInt(stk, int(c.align))
				stk = c.stkOff + int(c.size)
			}
		}
		return c, gp, fp, stk
	}

	ty := &f.Types[ins.Arg[0].Val]
	c = t.classifyAggregate(ty, f)
	if c.class&Cptr != 0 {
		c.size = 8
		if len(gp) > 0 {
			c.reg[0] = gp[0]
			c.ngp = 1
			c.nreg = 1
			gp = gp[1:]
		} else {
			c.class |= Cstk
			c.stkOff = alignUpInt(stk, 8)
			stk = c.stkOff + 8
		}
		return c, gp, fp, stk
	}

	if c.ishfa {
		if len(fp) >= int(c.nfp) {
			for n := uint8(0); n < c.nfp; n++ {
				c.reg[n] = fp[n]
			}
			fp = fp[c.nfp:]
		} else {
			c.class |= Cstk
			c.stkOff = alignUpInt(stk, int(c.align))
			stk = c.stkOff + int(c.size)
			fp = nil
		}
		return c, gp, fp, stk
	}

	if len(gp) >= int(c.ngp) {
		for n := uint8(0); n < c.ngp; n++ {
			c.reg[n] = gp[n]
		}
		gp = gp[c.ngp:]
	} else {
		c.class |= Cstk
		c.stkOff = alignUpInt(stk, int(c.align))
		stk = c.stkOff + int(c.size)
		gp = nil
	}
	return c, gp, fp, stk
}

// chunkOffset is the byte offset of the n-th register-sized piece.
// HFA doubles are 8 bytes apart, HFA floats 4 bytes apart, and non-HFA
// pieces are 8-byte eightbytes.
func chunkOffset(c *arm64Class, n uint8) uint64 {
	if c.ishfa {
		if c.hfaBase == ir.Kd {
			return uint64(n) * 8
		}
		return uint64(n) * 4
	}
	return uint64(n) * 8
}

// storeOpForClass returns the store instruction matching a value class.
func storeOpForClass(cls ir.Class) ir.Opcode {
	switch cls {
	case ir.Kw:
		return ir.Ostorew
	case ir.Ks:
		return ir.Ostores
	case ir.Kd:
		return ir.Ostored
	default:
		return ir.Ostorel
	}
}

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
		if cr.class&Cptr != 0 {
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
	if cr.class&Cptr == 0 {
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
			if c.class&Cstk != 0 {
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

		if c.class&Cptr != 0 {
			if c.class&Cstk != 0 {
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
		if c.class&Cstk != 0 {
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

// prepareVarargSave reserves the AAPCS64 register save area and saves the
// incoming argument registers before parameter lowering can clobber them.
// The va_list built by selvastart points into this area.
func (t *ARM64Target) prepareVarargSave(f *ir.Function) {
	dist := t.allocFrame(f, 192, 16)
	t.varargSaveDist = dist
	save := ir.Ref{Kind: ir.RFrame, Val: uint32(dist)}

	saves := make([]ir.Instruction, 0, 16)
	for n := 0; n < 8; n++ {
		saves = append(saves, ir.Instruction{
			Op: ir.Ostorel, Cls: ir.Kl,
			Arg: [3]ir.Ref{ir.PhysicalReg(X0 + n), save, ir.Undef},
			Off: int32(n * 8),
		})
	}
	for n := 0; n < 8; n++ {
		// AAPCS64 leaves 16 bytes per FP register in the save area. QBE
		// only has 32/64-bit scalar float values, so storing the low 64
		// bits is sufficient.
		saves = append(saves, ir.Instruction{
			Op: ir.Ostored, Cls: ir.Kd,
			Arg: [3]ir.Ref{ir.PhysicalReg(V0 + n), save, ir.Undef},
			Off: int32(64 + n*16),
		})
	}
	f.Start.Ins = append(saves, f.Start.Ins...)
}

// selvastart initializes the target va_list.
//
// ELF/AAPCS64 builds the five-word va_list backed by the register save area
// and the incoming stack. Apple passes all anonymous variadic arguments on the
// stack, so its va_list is just a pointer to the next stack argument.
func (t *ARM64Target) selvastart(f *ir.Function, ni *[]ir.Instruction, ins *ir.Instruction) {
	ap := ins.Arg[0]
	if !t.Apple {
		// AAPCS64 va_list layout:
		//   [0]  __stack   next stack argument
		//   [8]  __gr_top  end of the x0..x7 save area
		//   [16] __vr_top  end of the v0..v7 save area
		//   [24] __gr_offs signed offset from __gr_top to the next GPR
		//   [28] __vr_offs signed offset from __vr_top to the next FPR
		save := t.varargSaveDist

		stack := f.NewTmp("vastart", ir.Kl)
		*ni = append(*ni, ir.Instruction{
			Op: ir.Ocopy, Cls: ir.Kl, To: stack,
			Arg: [3]ir.Ref{{Kind: ir.RArg, Val: uint32(f.VarargStackOffset)}, ir.Undef, ir.Undef},
		})
		*ni = append(*ni, ir.Instruction{
			Op: ir.Ostorel, Cls: ir.Kl,
			Arg: [3]ir.Ref{stack, ap, ir.Undef},
		})

		grTop := f.NewTmp("vastart", ir.Kl)
		*ni = append(*ni, ir.Instruction{
			Op: ir.Ocopy, Cls: ir.Kl, To: grTop,
			Arg: [3]ir.Ref{{Kind: ir.RFrame, Val: uint32(save - 64)}, ir.Undef, ir.Undef},
		})
		*ni = append(*ni, ir.Instruction{
			Op: ir.Ostorel, Cls: ir.Kl,
			Arg: [3]ir.Ref{grTop, ap, ir.Undef}, Off: 8,
		})

		vrTop := f.NewTmp("vastart", ir.Kl)
		*ni = append(*ni, ir.Instruction{
			Op: ir.Ocopy, Cls: ir.Kl, To: vrTop,
			Arg: [3]ir.Ref{{Kind: ir.RFrame, Val: uint32(save - 192)}, ir.Undef, ir.Undef},
		})
		*ni = append(*ni, ir.Instruction{
			Op: ir.Ostorel, Cls: ir.Kl,
			Arg: [3]ir.Ref{vrTop, ap, ir.Undef}, Off: 16,
		})

		*ni = append(*ni, ir.Instruction{
			Op: ir.Ostorew, Cls: ir.Kw,
			Arg: [3]ir.Ref{ir.NewInt(int32((t.varargGP - 8) * 8)), ap, ir.Undef}, Off: 24,
		})
		*ni = append(*ni, ir.Instruction{
			Op: ir.Ostorew, Cls: ir.Kw,
			Arg: [3]ir.Ref{ir.NewInt(int32((t.varargFP - 8) * 16)), ap, ir.Undef}, Off: 28,
		})
		return
	}

	// Apple passes all anonymous variadic arguments on the stack and uses a
	// pointer-sized va_list.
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

// selvaarg loads one variadic argument.
func (t *ARM64Target) selvaarg(f *ir.Function, ni *[]ir.Instruction, ins *ir.Instruction) {
	if !t.Apple {
		// AAPCS64 chooses between the register save area and the incoming
		// stack without a branch. nr < 0 means a register is available;
		// mask becomes all ones in that case.
		ap := ins.Arg[0]
		offField := int32(24)
		topField := int32(8)
		step := int32(8)
		if ins.Cls.IsFloat() {
			offField = 28
			topField = 16
			step = 16
		}

		emit := func(op ir.Opcode, cls ir.Class, to, a, b ir.Ref, off int32) {
			*ni = append(*ni, ir.Instruction{
				Op: op, Cls: cls, To: to,
				Arg: [3]ir.Ref{a, b, ir.Undef}, Off: off,
			})
		}

		nr := f.NewTmp("vaarg", ir.Kl)
		emit(ir.Oloadsw, ir.Kl, nr, ap, ir.Undef, offField)
		top := f.NewTmp("vaarg", ir.Kl)
		emit(ir.Oload, ir.Kl, top, ap, ir.Undef, topField)
		regAddr := f.NewTmp("vaarg", ir.Kl)
		emit(ir.Oadd, ir.Kl, regAddr, top, nr, 0)
		stackPtr := f.NewTmp("vaarg", ir.Kl)
		emit(ir.Oload, ir.Kl, stackPtr, ap, ir.Undef, 0)

		mask := f.NewTmp("vaarg", ir.Kl)
		emit(ir.Osar, ir.Kl, mask, nr, ir.NewInt(63), 0)
		all := f.GetCon(^uint64(0))
		inv := f.NewTmp("vaarg", ir.Kl)
		emit(ir.Oxor, ir.Kl, inv, mask, all, 0)

		selectRef := func(yes, no ir.Ref) ir.Ref {
			a := f.NewTmp("vaarg", ir.Kl)
			emit(ir.Oand, ir.Kl, a, yes, mask, 0)
			b := f.NewTmp("vaarg", ir.Kl)
			emit(ir.Oand, ir.Kl, b, no, inv, 0)
			out := f.NewTmp("vaarg", ir.Kl)
			emit(ir.Oor, ir.Kl, out, a, b, 0)
			return out
		}

		loc := selectRef(regAddr, stackPtr)

		nrStep := f.NewTmp("vaarg", ir.Kl)
		emit(ir.Oadd, ir.Kl, nrStep, nr, ir.NewInt(step), 0)
		newNr := selectRef(nrStep, nr)
		emit(ir.Ostorew, ir.Kw, ir.Undef, newNr, ap, offField)

		stackStep := f.NewTmp("vaarg", ir.Kl)
		emit(ir.Oadd, ir.Kl, stackStep, stackPtr, ir.NewInt(8), 0)
		newStack := selectRef(stackPtr, stackStep)
		emit(ir.Ostorel, ir.Kl, ir.Undef, newStack, ap, 0)

		*ni = append(*ni, ir.Instruction{
			Op: ir.Oload, Cls: ins.Cls, To: ins.To,
			Arg: [3]ir.Ref{loc, ir.Undef, ir.Undef},
		})
		return
	}

	// Apple uses a pointer-sized va_list and eight-byte stack slots.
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
			c := arm64Class{class: Cstk, size: 8, align: 8, cls: [4]ir.Class{args[i].Cls}}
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
			if c.class&Cstk != 0 {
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
		if c.class&Cptr != 0 {
			if c.class&Cstk != 0 {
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

		if c.class&Cstk != 0 {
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
		if cr.class&Cptr != 0 {
			size = ty.Size
		}
		dist := t.allocFrame(f, int(size), int(cr.align))
		if cr.class&Cptr != 0 {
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
		if cr.class&Cptr == 0 {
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
