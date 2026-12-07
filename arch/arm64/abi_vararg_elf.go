package arm64

import "github.com/ugurkorkmaz/qbe-go/ir"

// prepareVarargSave reserves the AAPCS64 register save area and saves the
// incoming argument registers before parameter lowering can clobber them.
// The va_list built by selvastartELF points into this area.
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

// selvastartELF initializes the standard five-word AAPCS64 va_list:
//
//	[0]  __stack   next stack argument
//	[8]  __gr_top  end of the x0..x7 save area
//	[16] __vr_top  end of the v0..v7 save area
//	[24] __gr_offs signed offset from __gr_top to the next GPR
//	[28] __vr_offs signed offset from __vr_top to the next FPR
func (t *ARM64Target) selvastartELF(f *ir.Function, ni *[]ir.Instruction, ins *ir.Instruction) {
	ap := ins.Arg[0]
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
}

// selvaargELF chooses between the register save area and the incoming stack
// without a branch. nr < 0 means a register is available; mask becomes all
// ones in that case.
func (t *ARM64Target) selvaargELF(f *ir.Function, ni *[]ir.Instruction, ins *ir.Instruction) {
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
}
