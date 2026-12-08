package amd64

import "github.com/ugurkorkmaz/qbe-go/ir"

// amd64CallArg is one planned call argument.
type amd64CallArg struct {
	ins      ir.Instruction
	agg      amd64Agg
	isAgg    bool
	onStack  bool
	stkOff   int
	stkSize  int
	stage    [2]bool
	stageOff [2]int
	regs     [2]int
	nreg     int
}

// ABI0 lowers scalar and aggregate parameters, calls, and returns to the
// System V calling convention.
func (t *AMD64Target) ABI0(f *ir.Function) {
	t.err = nil
	t.varargGP, t.varargFP, t.varargStack, t.varargSave = 0, 0, 0, 0

	retInmem := false
	if f.Start != nil && f.RetTy >= 0 && f.RetTy < len(f.Types) {
		retInmem = t.classifyAggregate(&f.Types[f.RetTy], f).inmem
		if retInmem {
			dist := t.allocFrame(f, 8, 8)
			f.RetPtrSlot = dist
			save := ir.Instruction{
				Op: ir.Ostorel, Cls: ir.Kl,
				Arg: [3]ir.Ref{ir.PhysicalReg(RDI), {Kind: ir.RFrame, Val: uint32(dist)}, ir.Undef},
			}
			f.Start.Ins = append([]ir.Instruction{save}, f.Start.Ins...)
		}
	}

	if f.Start != nil {
		t.lowerParams(f, f.Start, retInmem)
	}
	if f.Variadic {
		t.setupVararg(f)
	}
	for _, b := range f.Blocks {
		t.lowerCalls(f, b)
		t.lowerRet(f, b)
	}
}

func (t *AMD64Target) lowerParams(f *ir.Function, b *ir.Block, retInmem bool) {
	gp, fp, stack := 0, 0, 0
	if retInmem {
		gp = 1
	}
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
		case ir.Opare:
			out = append(out, ir.Instruction{
				Op: ir.Ocopy, Cls: ir.Kl, To: ins.To,
				Arg: [3]ir.Ref{ir.PhysicalReg(RAX), ir.Undef, ir.Undef},
			})
		case ir.Oparc:
			if ins.Arg[0].Kind != ir.RType || int(ins.Arg[0].Val) >= len(f.Types) {
				t.fail("amd64: invalid aggregate parameter")
				out = append(out, ins)
				continue
			}
			ty := &f.Types[ins.Arg[0].Val]
			c := t.classifyAggregate(ty, f)
			if c.inmem {
				stack = alignUpInt(stack, int(c.align))
				out = append(out, ir.Instruction{
					Op: ir.Ocopy, Cls: ir.Kl, To: ins.To,
					Arg: [3]ir.Ref{{Kind: ir.RArg, Val: uint32(stack)}, ir.Undef, ir.Undef},
				})
				stack += int(c.size)
				continue
			}
			ni, ns := c.counts()
			if gp+ni <= len(sysvGPR) && fp+ns <= len(sysvFPR) {
				dist := t.allocFrame(f, int(c.size), int(c.align))
				save := ir.Ref{Kind: ir.RFrame, Val: uint32(dist)}
				gi, fi := gp, fp
				for n := 0; n < c.chunks(); n++ {
					cls := chunkClass(c, n)
					reg := 0
					if cls.IsFloat() {
						reg = sysvFPR[fi]
						fi++
					} else {
						reg = sysvGPR[gi]
						gi++
					}
					out = append(out, ir.Instruction{
						Op: storeOp(cls), Cls: cls,
						Arg: [3]ir.Ref{ir.PhysicalReg(reg), save, ir.Undef},
						Off: int32(n * 8),
					})
				}
				gp, fp = gi, fi
				out = append(out, ir.Instruction{
					Op: ir.Ocopy, Cls: ir.Kl, To: ins.To,
					Arg: [3]ir.Ref{save, ir.Undef, ir.Undef},
				})
			} else {
				stack = alignUpInt(stack, int(c.align))
				out = append(out, ir.Instruction{
					Op: ir.Ocopy, Cls: ir.Kl, To: ins.To,
					Arg: [3]ir.Ref{{Kind: ir.RArg, Val: uint32(stack)}, ir.Undef, ir.Undef},
				})
				stack += int(c.size)
			}
		default:
			out = append(out, ins)
		}
	}
	t.varargGP, t.varargFP, t.varargStack = gp, fp, stack
	f.VarargStackOffset = stack
	b.Ins = out
}

func (t *AMD64Target) lowerCalls(f *ir.Function, b *ir.Block) {
	out := make([]ir.Instruction, 0, len(b.Ins))
	var args []ir.Instruction
	for _, ins := range b.Ins {
		switch ins.Op {
		case ir.Oarg, ir.Oargc, ir.Oarge, ir.Oargv:
			args = append(args, ins)
			continue
		case ir.Ovastart:
			out = append(out, t.lowerVastart(f, ins)...)
			continue
		case ir.Ocall:
			out = append(out, t.lowerCall(f, args, ins)...)
			args = nil
		default:
			out = append(out, ins)
		}
	}
	b.Ins = out
}

func (t *AMD64Target) lowerCall(f *ir.Function, args []ir.Instruction, call ir.Instruction) []ir.Instruction {
	var out []ir.Instruction
	hasRetAgg := call.Arg[1].Kind == ir.RType
	var retAgg amd64Agg
	retInmem := false
	if hasRetAgg {
		if int(call.Arg[1].Val) >= len(f.Types) {
			t.fail("amd64: invalid aggregate call result")
			hasRetAgg = false
		} else {
			retAgg = t.classifyAggregate(&f.Types[call.Arg[1].Val], f)
			retInmem = retAgg.inmem
		}
	}

	gp, fp := 0, 0
	if retInmem {
		gp = 1
	}
	stack := 0
	fpMoves := 0
	variadic := false
	hasEnv := false
	var env ir.Ref
	plan := make([]amd64CallArg, 0, len(args))

	for _, arg := range args {
		switch arg.Op {
		case ir.Oargv:
			variadic = true
			continue
		case ir.Oarge:
			hasEnv = true
			env = arg.Arg[0]
			continue
		case ir.Oargc:
			if arg.Arg[0].Kind != ir.RType || int(arg.Arg[0].Val) >= len(f.Types) {
				t.fail("amd64: invalid aggregate call argument")
				continue
			}
			ty := &f.Types[arg.Arg[0].Val]
			c := t.classifyAggregate(ty, f)
			p := amd64CallArg{ins: arg, agg: c, isAgg: true}
			ni, ns := c.counts()
			if !c.inmem && gp+ni <= len(sysvGPR) && fp+ns <= len(sysvFPR) {
				gi, fi := gp, fp
				p.nreg = c.chunks()
				for n := 0; n < p.nreg; n++ {
					cls := chunkClass(c, n)
					p.stage[n] = cls.IsFloat()
					if cls.IsFloat() {
						p.regs[n] = sysvFPR[fi]
						fpMoves++
						fi++
					} else {
						p.regs[n] = sysvGPR[gi]
						gi++
					}
				}
				gp, fp = gi, fi
			} else {
				stack = alignUpInt(stack, int(c.align))
				p.onStack = true
				p.stkOff = stack
				p.stkSize = int(ty.Size)
				if p.stkSize == 0 {
					p.stkSize = int(c.size)
				}
				stack += int(c.size)
			}
			plan = append(plan, p)
		case ir.Oarg:
			p := amd64CallArg{ins: arg}
			if arg.Cls.IsFloat() {
				if fp < len(sysvFPR) {
					p.regs[0], p.nreg = sysvFPR[fp], 1
					p.stage[0] = true
					fpMoves++
					fp++
				} else {
					p.onStack, p.stkOff, p.stkSize = true, stack, 8
					stack += 8
				}
			} else {
				if gp < len(sysvGPR) {
					p.regs[0], p.nreg = sysvGPR[gp], 1
					gp++
				} else {
					p.onStack, p.stkOff, p.stkSize = true, stack, 8
					stack += 8
				}
			}
			plan = append(plan, p)
		}
	}

	if hasEnv && variadic {
		t.fail("amd64: variadic calls with env are not supported")
	}
	if fpMoves <= 1 {
		// One FP move cannot form a clobber cycle; skip memory staging.
		for i := range plan {
			plan[i].stage[0], plan[i].stage[1] = false, false
		}
	}

	stackBytes := alignUpInt(stack, 16)
	stageOff := stackBytes
	envStage := -1
	for i := range plan {
		p := &plan[i]
		if p.onStack {
			continue
		}
		if p.isAgg {
			for n := 0; n < p.nreg; n++ {
				if p.stage[n] {
					p.stageOff[n] = stageOff
					stageOff += 8
				}
			}
		} else if p.stage[0] {
			p.stageOff[0] = stageOff
			stageOff += 8
		}
	}
	if hasEnv {
		envStage = stageOff
		stageOff += 8
	}
	totalBytes := alignUpInt(stageOff, 16)
	if totalBytes > 0 {
		out = append(out, ir.Instruction{
			Op: ir.Osub, Cls: ir.Kl, To: ir.PhysicalReg(RSP),
			Arg: [3]ir.Ref{ir.PhysicalReg(RSP), ir.NewInt(int32(totalBytes)), ir.Undef},
		})
	}

	// Materialize stack arguments before any register argument is written.
	// The blit helper uses scratch registers only, so argument registers stay
	// untouched.
	for _, p := range plan {
		if !p.onStack {
			continue
		}
		if p.isAgg {
			if p.stkSize <= 0 {
				continue
			}
			addr := f.NewTmp("argc", ir.Kl)
			out = append(out, ir.Instruction{
				Op: ir.Oadd, Cls: ir.Kl, To: addr,
				Arg: [3]ir.Ref{ir.PhysicalReg(RSP), ir.NewInt(int32(p.stkOff)), ir.Undef},
			})
			out = append(out, ir.Instruction{
				Op: ir.Oblitn, Cls: ir.Kx,
				Arg: [3]ir.Ref{p.ins.Arg[1], addr, ir.NewInt(int32(p.stkSize))},
			})
			continue
		}
		out = append(out, ir.Instruction{
			Op: storeOp(p.ins.Cls), Cls: p.ins.Cls,
			Arg: [3]ir.Ref{p.ins.Arg[0], ir.PhysicalReg(RSP), ir.Undef},
			Off: int32(p.stkOff),
		})
	}

	// GPR arguments move directly: the allocator keeps call-live temporaries
	// out of the ABI registers. Floating-point and SSE chunks are staged
	// because every XMM register is caller-saved and allocatable.
	for _, p := range plan {
		if p.onStack {
			continue
		}
		if p.isAgg {
			for n := 0; n < p.nreg; n++ {
				if !p.stage[n] {
					continue
				}
				cls := chunkClass(p.agg, n)
				tmp := f.NewTmp("argstage", cls)
				out = append(out, ir.Instruction{
					Op: ir.Oload, Cls: cls, To: tmp,
					Arg: [3]ir.Ref{p.ins.Arg[1], ir.Undef, ir.Undef},
					Off: int32(n * 8),
				})
				out = append(out, ir.Instruction{
					Op: storeOp(cls), Cls: cls,
					Arg: [3]ir.Ref{tmp, ir.PhysicalReg(RSP), ir.Undef},
					Off: int32(p.stageOff[n]),
				})
			}
			continue
		}
		if !p.stage[0] {
			continue
		}
		out = append(out, ir.Instruction{
			Op: storeOp(p.ins.Cls), Cls: p.ins.Cls,
			Arg: [3]ir.Ref{p.ins.Arg[0], ir.PhysicalReg(RSP), ir.Undef},
			Off: int32(p.stageOff[0]),
		})
	}
	if hasEnv {
		out = append(out, ir.Instruction{
			Op: ir.Ostorel, Cls: ir.Kl,
			Arg: [3]ir.Ref{env, ir.PhysicalReg(RSP), ir.Undef},
			Off: int32(envStage),
		})
	}

	// Preserve an indirect call target before argument loads overwrite the
	// ABI registers it may live in.
	if call.Arg[0].Kind != ir.RSym {
		out = append(out, ir.Instruction{
			Op: ir.Ocopy, Cls: ir.Kl, To: ir.PhysicalReg(R11),
			Arg: [3]ir.Ref{call.Arg[0], ir.Undef, ir.Undef},
		})
		call.Arg[0] = ir.PhysicalReg(R11)
	}

	pad := 0
	if hasRetAgg {
		pad = t.allocFrame(f, int(retAgg.size), int(retAgg.align))
	}
	if retInmem {
		out = append(out, ir.Instruction{
			Op: ir.Ocopy, Cls: ir.Kl, To: ir.PhysicalReg(RDI),
			Arg: [3]ir.Ref{{Kind: ir.RFrame, Val: uint32(pad)}, ir.Undef, ir.Undef},
		})
	}

	for _, p := range plan {
		if p.onStack {
			continue
		}
		if p.isAgg {
			for n := 0; n < p.nreg; n++ {
				cls := chunkClass(p.agg, n)
				if p.stage[n] {
					out = append(out, ir.Instruction{
						Op: ir.Oload, Cls: cls, To: ir.PhysicalReg(p.regs[n]),
						Arg: [3]ir.Ref{ir.PhysicalReg(RSP), ir.Undef, ir.Undef},
						Off: int32(p.stageOff[n]),
					})
				} else {
					out = append(out, ir.Instruction{
						Op: ir.Oload, Cls: cls, To: ir.PhysicalReg(p.regs[n]),
						Arg: [3]ir.Ref{p.ins.Arg[1], ir.Undef, ir.Undef},
						Off: int32(n * 8),
					})
				}
			}
			continue
		}
		if p.stage[0] {
			out = append(out, ir.Instruction{
				Op: ir.Oload, Cls: p.ins.Cls, To: ir.PhysicalReg(p.regs[0]),
				Arg: [3]ir.Ref{ir.PhysicalReg(RSP), ir.Undef, ir.Undef},
				Off: int32(p.stageOff[0]),
			})
		} else {
			out = append(out, ir.Instruction{
				Op: ir.Ocopy, Cls: p.ins.Cls, To: ir.PhysicalReg(p.regs[0]),
				Arg: [3]ir.Ref{p.ins.Arg[0], ir.Undef, ir.Undef},
			})
		}
	}
	if hasEnv {
		out = append(out, ir.Instruction{
			Op: ir.Oload, Cls: ir.Kl, To: ir.PhysicalReg(RAX),
			Arg: [3]ir.Ref{ir.PhysicalReg(RSP), ir.Undef, ir.Undef},
			Off: int32(envStage),
		})
	}
	if variadic && !hasEnv {
		// System V requires the number of vector registers used in AL
		// for calls to variadic functions.
		out = append(out, ir.Instruction{
			Op: ir.Ocopy, Cls: ir.Kw, To: ir.PhysicalReg(RAX),
			Arg: [3]ir.Ref{ir.NewInt(int32(fp)), ir.Undef, ir.Undef},
		})
	}

	callTo := call.To
	callCls := call.Cls
	call.To = ir.Undef
	call.Arg[1] = ir.Undef
	call.Cls = ir.Kx
	out = append(out, call)

	if totalBytes > 0 {
		out = append(out, ir.Instruction{
			Op: ir.Oadd, Cls: ir.Kl, To: ir.PhysicalReg(RSP),
			Arg: [3]ir.Ref{ir.PhysicalReg(RSP), ir.NewInt(int32(totalBytes)), ir.Undef},
		})
	}

	if hasRetAgg {
		if !retInmem {
			gi, fi := 0, 0
			for n := 0; n < retAgg.chunks(); n++ {
				reg := retChunkReg(retAgg, n, &gi, &fi)
				out = append(out, ir.Instruction{
					Op: storeOp(chunkClass(retAgg, n)), Cls: chunkClass(retAgg, n),
					Arg: [3]ir.Ref{ir.PhysicalReg(reg), {Kind: ir.RFrame, Val: uint32(pad)}, ir.Undef},
					Off: int32(n * 8),
				})
			}
		}
		if callTo != ir.Undef {
			out = append(out, ir.Instruction{
				Op: ir.Ocopy, Cls: ir.Kl, To: callTo,
				Arg: [3]ir.Ref{{Kind: ir.RFrame, Val: uint32(pad)}, ir.Undef, ir.Undef},
			})
		}
		return out
	}

	if callTo != ir.Undef {
		retReg := RAX
		if callCls.IsFloat() {
			retReg = XMM0
		}
		out = append(out, ir.Instruction{
			Op: ir.Ocopy, Cls: callCls, To: callTo,
			Arg: [3]ir.Ref{ir.PhysicalReg(retReg), ir.Undef, ir.Undef},
		})
	}
	return out
}

func retChunkReg(c amd64Agg, n int, gi, fi *int) int {
	if chunkClass(c, n).IsFloat() {
		r := XMM0 + *fi
		*fi++
		return r
	}
	r := RAX
	if *gi == 1 {
		r = RDX
	}
	*gi++
	return r
}

func (t *AMD64Target) lowerRet(f *ir.Function, b *ir.Block) {
	if b.Jmp.Type != ir.Jretc {
		return
	}
	if f.RetTy < 0 || f.RetTy >= len(f.Types) {
		t.fail("amd64: invalid aggregate return")
		return
	}
	ty := &f.Types[f.RetTy]
	c := t.classifyAggregate(ty, f)
	if c.inmem {
		if f.RetPtrSlot == 0 {
			t.fail("amd64: missing aggregate return pointer")
			return
		}
		sret := f.NewTmp("sret", ir.Kl)
		b.Ins = append(b.Ins,
			ir.Instruction{
				Op: ir.Oload, Cls: ir.Kl, To: sret,
				Arg: [3]ir.Ref{{Kind: ir.RFrame, Val: uint32(f.RetPtrSlot)}, ir.Undef, ir.Undef},
			},
			ir.Instruction{
				Op: ir.Oblitn, Cls: ir.Kx,
				Arg: [3]ir.Ref{b.Jmp.Arg, sret, ir.NewInt(int32(ty.Size))},
			},
			ir.Instruction{
				Op: ir.Ocopy, Cls: ir.Kl, To: ir.PhysicalReg(RAX),
				Arg: [3]ir.Ref{sret, ir.Undef, ir.Undef},
			},
		)
	} else {
		gi, fi := 0, 0
		for n := 0; n < c.chunks(); n++ {
			reg := retChunkReg(c, n, &gi, &fi)
			b.Ins = append(b.Ins, ir.Instruction{
				Op: ir.Oload, Cls: chunkClass(c, n), To: ir.PhysicalReg(reg),
				Arg: [3]ir.Ref{b.Jmp.Arg, ir.Undef, ir.Undef},
				Off: int32(n * 8),
			})
		}
	}
	b.Jmp = ir.Jump{Type: ir.Jjmp, Arg: ir.Undef}
}

// setupVararg reserves the System V register save area and saves the incoming
// argument registers before any parameter copies can clobber them.
func (t *AMD64Target) setupVararg(f *ir.Function) {
	if f.Start == nil {
		return
	}
	base := (f.FrameSize + 15) &^ 15
	t.varargSave = base + 176
	f.FrameSize = t.varargSave
	save := ir.Ref{Kind: ir.RFrame, Val: uint32(t.varargSave)}
	saves := make([]ir.Instruction, 0, len(sysvGPR)+len(sysvFPR))
	for n, reg := range sysvGPR {
		saves = append(saves, ir.Instruction{
			Op: ir.Ostorel, Cls: ir.Kl,
			Arg: [3]ir.Ref{ir.PhysicalReg(reg), save, ir.Undef},
			Off: int32(n * 8),
		})
	}
	for n, reg := range sysvFPR {
		saves = append(saves, ir.Instruction{
			Op: ir.Ostored, Cls: ir.Kd,
			Arg: [3]ir.Ref{ir.PhysicalReg(reg), save, ir.Undef},
			Off: int32(48 + n*16),
		})
	}
	f.Start.Ins = append(saves, f.Start.Ins...)
}

// lowerVastart initializes a System V va_list at the pointer in Arg[0].
func (t *AMD64Target) lowerVastart(f *ir.Function, ins ir.Instruction) []ir.Instruction {
	ap := ins.Arg[0]
	gpOff := t.varargGP * 8
	fpOff := 48 + t.varargFP*16
	overflow := f.NewTmp("vastart", ir.Kl)
	save := f.NewTmp("vastart", ir.Kl)
	return []ir.Instruction{
		{
			Op: ir.Ostorew, Cls: ir.Kw,
			Arg: [3]ir.Ref{ir.NewInt(int32(gpOff)), ap, ir.Undef},
		},
		{
			Op: ir.Ostorew, Cls: ir.Kw, Off: 4,
			Arg: [3]ir.Ref{ir.NewInt(int32(fpOff)), ap, ir.Undef},
		},
		{
			Op: ir.Ocopy, Cls: ir.Kl, To: overflow,
			Arg: [3]ir.Ref{{Kind: ir.RArg, Val: uint32(t.varargStack)}, ir.Undef, ir.Undef},
		},
		{
			Op: ir.Ostorel, Cls: ir.Kl, Off: 8,
			Arg: [3]ir.Ref{overflow, ap, ir.Undef},
		},
		{
			Op: ir.Ocopy, Cls: ir.Kl, To: save,
			Arg: [3]ir.Ref{{Kind: ir.RFrame, Val: uint32(t.varargSave)}, ir.Undef, ir.Undef},
		},
		{
			Op: ir.Ostorel, Cls: ir.Kl, Off: 16,
			Arg: [3]ir.Ref{save, ap, ir.Undef},
		},
	}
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
