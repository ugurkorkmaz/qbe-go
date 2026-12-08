// Package amd64 implements the scalar Linux/System V AMD64 target.
//
// This is the first spike of the AMD64 backend. It covers scalar integer and
// floating-point values, memory loads/stores, comparisons, branches, and
// direct calls. Aggregates, variadics, TLS, dynamic allocation, and blits are
// rejected explicitly for now.
package amd64

import (
	"fmt"
	"io"
	"os"

	"github.com/ugurkorkmaz/qbe-go/arch"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// AMD64 specific register constants according to the System V ABI.
const (
	RAX = iota
	RCX
	RDX
	RBX
	RSP
	RBP
	RSI
	RDI
	R8
	R9
	R10
	R11 // emitter scratch, not available to the allocator
	R12
	R13
	R14
	R15
	XMM0
	XMM1
	XMM2
	XMM3
	XMM4
	XMM5
	XMM6
	XMM7
)

var gprNames = []string{
	"rax", "rcx", "rdx", "rbx", "rsp", "rbp", "rsi", "rdi",
	"r8", "r9", "r10", "r11", "r12", "r13", "r14", "r15",
}

var gpr32Names = []string{
	"eax", "ecx", "edx", "ebx", "esp", "ebp", "esi", "edi",
	"r8d", "r9d", "r10d", "r11d", "r12d", "r13d", "r14d", "r15d",
}

var gpr8Names = []string{
	"al", "cl", "dl", "bl", "spl", "bpl", "sil", "dil",
	"r8b", "r9b", "r10b", "r11b", "r12b", "r13b", "r14b", "r15b",
}

// System V ABI parameter/argument registers.
var sysvGPR = []int{RDI, RSI, RDX, RCX, R8, R9}
var sysvFPR = []int{XMM0, XMM1, XMM2, XMM3, XMM4, XMM5, XMM6, XMM7}

// AMD64Target is the concrete AMD64 backend state.
type AMD64Target struct {
	Out            io.Writer
	CurrentGlobals []string
	err            error
}

func (t *AMD64Target) Name() string { return "amd64" }
func (t *AMD64Target) w() io.Writer {
	if t.Out != nil {
		return t.Out
	}
	return os.Stdout
}

func (t *AMD64Target) Registers() arch.RegConfig {
	return arch.RegConfig{
		GPRMask: 1<<16 - 1,
		FPRMask: 0xff << 16,
		CallerSaved: (1 << 0) | (1 << 1) | (1 << 2) | (1 << 6) | (1 << 7) |
			(1 << 8) | (1 << 9) | (1 << 10) | (1 << 11) | (0xff << 16),
		CallArgs: (1 << 1) | (1 << 2) | (1 << 6) | (1 << 7) | (1 << 8) | (1 << 9) |
			(0xff << 16),
		CalleeSaved: (1 << 3) | (1 << 5) | (1 << 12) | (1 << 13) | (1 << 14) | (1 << 15),
		// RAX, RCX, and RDX are reserved for the emitter's division,
		// shift, and comparison sequences; R11 is the general scratch.
		GPRAllocOrder: []int{
			RSI, RDI, R8, R9, R10, RBX, R12, R13, R14, R15,
		},
		FPRAllocOrder: []int{XMM0, XMM1, XMM2, XMM3, XMM4, XMM5, XMM6, XMM7},
		GPRSpillLimit: 8,
		FPRSpillLimit: 8,
		CallLiveGPR:   2,
		CallLiveFPR:   2,
	}
}

func (t *AMD64Target) RegName(r int) string {
	if r >= 0 && r < 16 {
		return gprNames[r]
	}
	if r >= XMM0 && r < XMM0+8 {
		return fmt.Sprintf("xmm%d", r-XMM0)
	}
	return fmt.Sprintf("reg%d", r)
}

func (t *AMD64Target) Reg32(r int) string {
	if r >= 0 && r < 16 {
		return gpr32Names[r]
	}
	return t.RegName(r)
}

func (t *AMD64Target) Reg8(r int) string {
	if r >= 0 && r < 16 {
		return gpr8Names[r]
	}
	return "al"
}

func (t *AMD64Target) scratchReg(cls ir.Class) string {
	if cls == ir.Kw || cls == ir.Kb || cls == ir.Kh {
		return "%r11d"
	}
	return "%r11"
}

// Simplify is currently a no-op for the AMD64 spike.
func (t *AMD64Target) Simplify(f *ir.Function) {}

func (t *AMD64Target) fail(format string, args ...any) {
	if t.err == nil {
		t.err = fmt.Errorf(format, args...)
	}
}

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
			for _, arg := range args {
				if arg.Cls.IsFloat() {
					if fp >= len(sysvFPR) {
						t.fail("amd64: stack arguments are not supported yet")
						continue
					}
					out = append(out, ir.Instruction{
						Op: ir.Ocopy, Cls: arg.Cls,
						To:  ir.PhysicalReg(sysvFPR[fp]),
						Arg: [3]ir.Ref{arg.Arg[0], ir.Undef, ir.Undef},
					})
					fp++
				} else {
					if gp >= len(sysvGPR) {
						t.fail("amd64: stack arguments are not supported yet")
						continue
					}
					out = append(out, ir.Instruction{
						Op: ir.Ocopy, Cls: arg.Cls,
						To:  ir.PhysicalReg(sysvGPR[gp]),
						Arg: [3]ir.Ref{arg.Arg[0], ir.Undef, ir.Undef},
					})
					gp++
				}
			}
			args = nil
			to := ins.To
			ins.To = ir.Undef
			out = append(out, ins)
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

// Emit writes one function as ELF/System V AMD64 assembly.
func (t *AMD64Target) Emit(f *ir.Function, globals []string) error {
	t.err = nil
	t.CurrentGlobals = globals
	pfx := ""
	fmt.Fprintf(t.w(), ".section .note.GNU-stack,\"\",@progbits\n")
	fmt.Fprintf(t.w(), ".text\n")
	if f.Exported {
		fmt.Fprintf(t.w(), ".globl %s%s\n", pfx, f.Name)
	}
	fmt.Fprintf(t.w(), ".type %s%s, @function\n", pfx, f.Name)
	fmt.Fprintf(t.w(), "%s%s:\n", pfx, f.Name)

	base := (f.FrameSize + 15) &^ 15
	total := base + 8*len(f.CalleeSaved)
	total = (total + 15) &^ 15
	fmt.Fprintf(t.w(), "\tpushq %%rbp\n\tmovq %%rsp, %%rbp\n")
	if total > 0 {
		fmt.Fprintf(t.w(), "\tsubq $%d, %%rsp\n", total)
	}
	for i, reg := range f.CalleeSaved {
		fmt.Fprintf(t.w(), "\tmovq %s, -%d(%%rbp)\n", t.asmReg(reg), base+8*(i+1))
	}

	for i, b := range f.Blocks {
		fmt.Fprintf(t.w(), ".L%s_%d:\n", f.Name, b.Id)
		for _, ins := range b.Ins {
			t.emitIns(ins, f)
		}
		var next *ir.Block
		if i+1 < len(f.Blocks) {
			next = f.Blocks[i+1]
		}
		t.emitJump(b, f, next, base)
	}
	fmt.Fprintf(t.w(), ".size %s%s, .-%s%s\n", pfx, f.Name, pfx, f.Name)
	return t.err
}

func (t *AMD64Target) emitEpilogue(f *ir.Function, base int) {
	for i, reg := range f.CalleeSaved {
		fmt.Fprintf(t.w(), "\tmovq -%d(%%rbp), %s\n", base+8*(i+1), t.asmReg(reg))
	}
	fmt.Fprintf(t.w(), "\tleave\n\tret\n")
}

func (t *AMD64Target) emitJump(b *ir.Block, f *ir.Function, next *ir.Block, base int) {
	switch b.Jmp.Type {
	case ir.Jjmp:
		if b.S1 == nil {
			t.emitEpilogue(f, base)
			return
		}
		if b.S1 == next {
			return
		}
		fmt.Fprintf(t.w(), "\tjmp .L%s_%d\n", f.Name, b.S1.Id)
	case ir.Jjnz:
		if b.Jmp.Arg.Kind == ir.RInt || b.Jmp.Arg.Kind == ir.RCon {
			target := b.S2
			if t.immValue(b.Jmp.Arg, f) != 0 {
				target = b.S1
			}
			if target != next {
				fmt.Fprintf(t.w(), "\tjmp .L%s_%d\n", f.Name, target.Id)
			}
			return
		}
		arg := t.Reg32Name(b.Jmp.Arg, ir.Kw, f)
		fmt.Fprintf(t.w(), "\ttest %s, %s\n", arg, arg)
		if b.S2 == next {
			fmt.Fprintf(t.w(), "\tjne .L%s_%d\n", f.Name, b.S1.Id)
		} else if b.S1 == next {
			fmt.Fprintf(t.w(), "\tje .L%s_%d\n", f.Name, b.S2.Id)
		} else {
			fmt.Fprintf(t.w(), "\tjne .L%s_%d\n", f.Name, b.S1.Id)
			fmt.Fprintf(t.w(), "\tjmp .L%s_%d\n", f.Name, b.S2.Id)
		}
	case ir.Jret, ir.Jretw, ir.Jretl, ir.Jrets, ir.Jretd:
		if b.Jmp.Type != ir.Jret && b.Jmp.Arg != ir.Undef {
			retReg := RAX
			if b.Jmp.Type == ir.Jrets || b.Jmp.Type == ir.Jretd {
				retReg = XMM0
			}
			t.emitCopy(ir.Instruction{
				Op: ir.Ocopy, Cls: b.Jmp.Type.Class(), To: ir.PhysicalReg(retReg),
				Arg: [3]ir.Ref{b.Jmp.Arg, ir.Undef, ir.Undef},
			}, f)
		}
		t.emitEpilogue(f, base)
	case ir.Jretc:
		t.fail("amd64: aggregate returns are not supported")
	default:
		t.fail("amd64: unsupported terminator %v", b.Jmp.Type)
	}
}

func (t *AMD64Target) emitIns(ins ir.Instruction, f *ir.Function) {
	switch ins.Op {
	case ir.Onop:
		return
	case ir.Ocopy:
		t.emitCopy(ins, f)
	case ir.Oadd, ir.Osub, ir.Omul, ir.Oand, ir.Oor, ir.Oxor:
		t.emitBinop(ins, f)
	case ir.Oneg:
		dst := t.reg(ins.To, ins.Cls, f)
		fmt.Fprintf(t.w(), "\tneg%s %s\n", t.suffix(ins.Cls), dst)
	case ir.Odiv, ir.Oudiv, ir.Orem, ir.Ourem:
		t.emitDiv(ins, f)
	case ir.Osar, ir.Oshr, ir.Oshl:
		t.emitShift(ins, f)
	case ir.Oload, ir.Oloadsb, ir.Oloadub, ir.Oloadsh, ir.Oloaduh,
		ir.Oloadsw, ir.Oloaduw:
		t.emitLoad(ins, f)
	case ir.Ostoreb, ir.Ostoreh, ir.Ostorew, ir.Ostorel, ir.Ostores, ir.Ostored:
		t.emitStore(ins, f)
	case ir.Oextsb, ir.Oextub, ir.Oextsh, ir.Oextuh, ir.Oextsw, ir.Oextuw:
		t.emitExt(ins, f)
	case ir.Ocall:
		target := t.formatRef(ins.Arg[0], ir.Kl, f)
		if ins.Arg[0].Kind == ir.RReg {
			fmt.Fprintf(t.w(), "\tcall *%s\n", target)
		} else {
			fmt.Fprintf(t.w(), "\tcall %s\n", target)
		}
	case ir.Oceqw, ir.Ocnew, ir.Ocsltw, ir.Ocslew, ir.Ocsgtw, ir.Ocsgew,
		ir.Ocultw, ir.Oculew:
		t.emitIntCmp(ins, f)
	case ir.Oceql, ir.Ocnel, ir.Ocsltl, ir.Ocslel, ir.Ocsgtl, ir.Ocsgel,
		ir.Ocultl, ir.Oculel:
		t.emitIntCmp(ins, f)
	case ir.Oalloc4, ir.Oalloc8, ir.Oalloc16:
		t.fail("amd64: dynamic alloc is not supported yet")
	case ir.Opar, ir.Oparc, ir.Opare, ir.Oarg, ir.Oargc, ir.Oarge, ir.Oargv,
		ir.Ovastart, ir.Ovaarg, ir.Oblit, ir.Omadd, ir.Omsub, ir.Otlsaddr:
		t.fail("amd64: unsupported instruction %s", ins.Op)
	default:
		t.fail("amd64: unsupported instruction %s", ins.Op)
	}
}

func (t *AMD64Target) emitCopy(ins ir.Instruction, f *ir.Function) {
	dst := t.reg(ins.To, ins.Cls, f)
	src := ins.Arg[0]
	switch src.Kind {
	case ir.RReg:
		fmt.Fprintf(t.w(), "\t%s %s, %s\n", t.mov(ins.Cls), t.formatRef(src, ins.Cls, f), dst)
	case ir.RInt:
		fmt.Fprintf(t.w(), "\tmov%s $%d, %s\n", t.suffix(ins.Cls), int32(src.Val), dst)
	case ir.RCon:
		val := f.Constants[src.Val].Val
		if ins.Cls == ir.Ks || ins.Cls == ir.Kd {
			t.fail("amd64: floating-point constants are not supported yet")
			return
		}
		if val > 0xffffffff {
			fmt.Fprintf(t.w(), "\tmovabsq $%d, %s\n", val, dst)
		} else {
			fmt.Fprintf(t.w(), "\tmovl $%d, %s\n", uint32(val), dst)
		}
	case ir.RSym:
		fmt.Fprintf(t.w(), "\tleaq %s(%%rip), %s\n", t.formatRef(src, ir.Kl, f), dst)
	case ir.RFrame, ir.RSlot, ir.RArg:
		fmt.Fprintf(t.w(), "\t%s %s, %s\n", t.mov(ins.Cls), t.addr(src, 0), dst)
	default:
		t.fail("amd64: unsupported copy source %v", src.Kind)
	}
}

func (t *AMD64Target) emitBinop(ins ir.Instruction, f *ir.Function) {
	op := map[ir.Opcode]string{
		ir.Oadd: "add", ir.Osub: "sub", ir.Omul: "imul",
		ir.Oand: "and", ir.Oor: "or", ir.Oxor: "xor",
	}[ins.Op]
	if ins.Cls.IsFloat() {
		op = map[ir.Opcode]string{ir.Oadd: "add", ir.Osub: "sub", ir.Omul: "mul"}[ins.Op]
		if op == "" {
			t.fail("amd64: unsupported float operation %s", ins.Op)
			return
		}
		sfx := "sd"
		if ins.Cls == ir.Ks {
			sfx = "ss"
		}
		dst := t.reg(ins.To, ins.Cls, f)
		a := t.floatReg(ins.Arg[0], ins.Cls, f, XMM0)
		b := t.floatReg(ins.Arg[1], ins.Cls, f, XMM1)
		fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", sfx, a, dst)
		fmt.Fprintf(t.w(), "\t%s%s %s, %s\n", op, sfx, b, dst)
		return
	}
	dst := t.reg(ins.To, ins.Cls, f)
	a := t.intOperand(ins.Arg[0], ins.Cls, f)
	b := t.intOperand(ins.Arg[1], ins.Cls, f)
	if ins.Op == ir.Omul && (ins.Arg[1].Kind == ir.RInt || ins.Arg[1].Kind == ir.RCon) {
		if dst != a {
			fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", t.suffix(ins.Cls), a, dst)
		}
		fmt.Fprintf(t.w(), "\timul%s %s, %s, %s\n", t.suffix(ins.Cls), b, dst, dst)
		return
	}
	commutative := ins.Op == ir.Oadd || ins.Op == ir.Omul || ins.Op == ir.Oand || ins.Op == ir.Oor || ins.Op == ir.Oxor
	if dst == a {
		fmt.Fprintf(t.w(), "\t%s%s %s, %s\n", op, t.suffix(ins.Cls), b, dst)
		return
	}
	if commutative && dst == b {
		fmt.Fprintf(t.w(), "\t%s%s %s, %s\n", op, t.suffix(ins.Cls), a, dst)
		return
	}
	if dst == b {
		scratch := t.scratchReg(ins.Cls)
		fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", t.suffix(ins.Cls), b, scratch)
		fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", t.suffix(ins.Cls), a, dst)
		fmt.Fprintf(t.w(), "\t%s%s %s, %s\n", op, t.suffix(ins.Cls), scratch, dst)
		return
	}
	fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", t.suffix(ins.Cls), a, dst)
	fmt.Fprintf(t.w(), "\t%s%s %s, %s\n", op, t.suffix(ins.Cls), b, dst)
}

func (t *AMD64Target) emitDiv(ins ir.Instruction, f *ir.Function) {
	if ins.Cls != ir.Kw && ins.Cls != ir.Kl {
		t.fail("amd64: division is only implemented for integers")
		return
	}
	sfx := t.suffix(ins.Cls)
	ax, dx := "%rax", "%rdx"
	if ins.Cls == ir.Kw {
		ax, dx = "%eax", "%edx"
	}
	src1 := t.intOperand(ins.Arg[0], ins.Cls, f)
	src2 := t.intOperand(ins.Arg[1], ins.Cls, f)
	scratch := t.scratchReg(ins.Cls)
	fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", sfx, src1, scratch)
	fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", sfx, scratch, ax)
	fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", sfx, src2, scratch)
	if ins.Op == ir.Odiv || ins.Op == ir.Orem {
		fmt.Fprintf(t.w(), "\t%s\n", map[ir.Class]string{ir.Kw: "cltd", ir.Kl: "cqto"}[ins.Cls])
		fmt.Fprintf(t.w(), "\tidiv%s %s\n", map[ir.Class]string{ir.Kw: "l", ir.Kl: "q"}[ins.Cls], scratch)
	} else {
		fmt.Fprintf(t.w(), "\txor %s, %s\n", dx, dx)
		fmt.Fprintf(t.w(), "\tdiv%s %s\n", map[ir.Class]string{ir.Kw: "l", ir.Kl: "q"}[ins.Cls], scratch)
	}
	result := ax
	if ins.Op == ir.Orem || ins.Op == ir.Ourem {
		result = dx
	}
	dst := t.reg(ins.To, ins.Cls, f)
	fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", sfx, result, dst)
}

func (t *AMD64Target) emitShift(ins ir.Instruction, f *ir.Function) {
	op := map[ir.Opcode]string{ir.Osar: "sar", ir.Oshr: "shr", ir.Oshl: "shl"}[ins.Op]
	dst := t.reg(ins.To, ins.Cls, f)
	src := t.intOperand(ins.Arg[0], ins.Cls, f)
	fmt.Fprintf(t.w(), "\tmov%s %s, %s\n", t.suffix(ins.Cls), src, dst)
	if ins.Arg[1].Kind == ir.RInt || ins.Arg[1].Kind == ir.RCon {
		imm := t.immValue(ins.Arg[1], f)
		fmt.Fprintf(t.w(), "\t%s%s $%d, %s\n", op, t.suffix(ins.Cls), imm, dst)
		return
	}
	shift := t.intOperand(ins.Arg[1], ir.Kw, f)
	if shift != "%ecx" {
		fmt.Fprintf(t.w(), "\tmovl %s, %%ecx\n", shift)
	}
	fmt.Fprintf(t.w(), "\t%s%s %%cl, %s\n", op, t.suffix(ins.Cls), dst)
}

func (t *AMD64Target) emitIntCmp(ins ir.Instruction, f *ir.Function) {
	cond := map[ir.Opcode]string{
		ir.Oceqw: "e", ir.Ocnew: "ne",
		ir.Ocsltw: "l", ir.Ocslew: "le", ir.Ocsgtw: "g", ir.Ocsgew: "ge",
		ir.Ocultw: "b", ir.Oculew: "be",
		ir.Oceql: "e", ir.Ocnel: "ne",
		ir.Ocsltl: "l", ir.Ocslel: "le", ir.Ocsgtl: "g", ir.Ocsgel: "ge",
		ir.Ocultl: "b", ir.Oculel: "be",
	}[ins.Op]
	if cond == "" {
		t.fail("amd64: unsupported comparison %s", ins.Op)
		return
	}
	src1 := t.intOperand(ins.Arg[0], ins.Cls, f)
	src2 := t.intOperand(ins.Arg[1], ins.Cls, f)
	fmt.Fprintf(t.w(), "\tcmp%s %s, %s\n", t.suffix(ins.Cls), src2, src1)
	dst := t.Reg32Name(ins.To, ir.Kw, f)
	dst8 := "%al"
	if ins.To.Kind == ir.RReg {
		dst8 = "%" + t.Reg8(int(ins.To.Val))
	}
	fmt.Fprintf(t.w(), "\tset%s %s\n", cond, dst8)
	fmt.Fprintf(t.w(), "\tmovzbl %s, %s\n", dst8, dst)
}

func (t *AMD64Target) emitExt(ins ir.Instruction, f *ir.Function) {
	dst := t.reg(ins.To, ins.Cls, f)
	src := t.formatRef(ins.Arg[0], ir.Kw, f)
	wide := ins.Cls == ir.Kl
	switch ins.Op {
	case ir.Oextsb:
		if wide {
			fmt.Fprintf(t.w(), "\tmovsbq %s, %s\n", src, dst)
		} else {
			fmt.Fprintf(t.w(), "\tmovsbl %s, %s\n", src, dst)
		}
	case ir.Oextub:
		if wide {
			fmt.Fprintf(t.w(), "\tmovzbq %s, %s\n", src, dst)
		} else {
			fmt.Fprintf(t.w(), "\tmovzbl %s, %s\n", src, dst)
		}
	case ir.Oextsh:
		if wide {
			fmt.Fprintf(t.w(), "\tmovswq %s, %s\n", src, dst)
		} else {
			fmt.Fprintf(t.w(), "\tmovswl %s, %s\n", src, dst)
		}
	case ir.Oextuh:
		if wide {
			fmt.Fprintf(t.w(), "\tmovzwq %s, %s\n", src, dst)
		} else {
			fmt.Fprintf(t.w(), "\tmovzwl %s, %s\n", src, dst)
		}
	case ir.Oextsw:
		fmt.Fprintf(t.w(), "\tmovslq %s, %s\n", src, dst)
	case ir.Oextuw:
		fmt.Fprintf(t.w(), "\tmovl %s, %s\n", src, dst)
	}
}

func (t *AMD64Target) emitLoad(ins ir.Instruction, f *ir.Function) {
	dst := t.reg(ins.To, ins.Cls, f)
	addr := t.addr(ins.Arg[0], ins.Off)
	mnemonic := t.mov(ins.Cls)
	wide := ins.Cls == ir.Kl
	switch ins.Op {
	case ir.Oloadsb:
		if wide {
			mnemonic = "movsbq"
		} else {
			mnemonic = "movsbl"
		}
	case ir.Oloadub:
		if wide {
			mnemonic = "movzbq"
		} else {
			mnemonic = "movzbl"
		}
	case ir.Oloadsh:
		if wide {
			mnemonic = "movswq"
		} else {
			mnemonic = "movswl"
		}
	case ir.Oloaduh:
		if wide {
			mnemonic = "movzwq"
		} else {
			mnemonic = "movzwl"
		}
	case ir.Oloadsw:
		mnemonic = "movslq"
	case ir.Oloaduw:
		mnemonic = "movl"
	}
	fmt.Fprintf(t.w(), "\t%s %s, %s\n", mnemonic, addr, dst)
}

func (t *AMD64Target) emitStore(ins ir.Instruction, f *ir.Function) {
	addr := t.addr(ins.Arg[1], ins.Off)
	src := t.formatRef(ins.Arg[0], ins.Cls, f)
	if !ins.Cls.IsFloat() {
		src = t.intOperand(ins.Arg[0], ins.Cls, f)
	}
	mnemonic := map[ir.Opcode]string{
		ir.Ostoreb: "movb", ir.Ostoreh: "movw", ir.Ostorew: "movl",
		ir.Ostorel: "movq", ir.Ostores: "movss", ir.Ostored: "movsd",
	}[ins.Op]
	if mnemonic == "" {
		mnemonic = t.mov(ins.Cls)
	}
	fmt.Fprintf(t.w(), "\t%s %s, %s\n", mnemonic, src, addr)
}

func (t *AMD64Target) intOperand(r ir.Ref, cls ir.Class, f *ir.Function) string {
	switch r.Kind {
	case ir.RInt:
		return fmt.Sprintf("$%d", int32(r.Val))
	case ir.RCon:
		return fmt.Sprintf("$%d", f.Constants[r.Val].Val)
	}
	return t.formatRef(r, cls, f)
}

func (t *AMD64Target) floatReg(r ir.Ref, cls ir.Class, f *ir.Function, fallback int) string {
	if r.Kind == ir.RReg && r.Val >= XMM0 {
		return t.formatRef(r, cls, f)
	}
	return t.RegName(fallback)
}

func (t *AMD64Target) reg(r ir.Ref, cls ir.Class, f *ir.Function) string {
	if r.Kind != ir.RReg {
		t.fail("amd64: expected a register destination, got %v", r.Kind)
		return "%rax"
	}
	return t.formatRef(r, cls, f)
}

func (t *AMD64Target) Reg32Name(r ir.Ref, cls ir.Class, f *ir.Function) string {
	if r.Kind == ir.RReg {
		if r.Val >= XMM0 {
			return t.formatRef(r, cls, f)
		}
		return "%" + t.Reg32(int(r.Val))
	}
	return t.formatRef(r, cls, f)
}

func (t *AMD64Target) formatRef(r ir.Ref, cls ir.Class, f *ir.Function) string {
	switch r.Kind {
	case ir.RReg:
		if r.Val >= XMM0 {
			return "%" + t.RegName(int(r.Val))
		}
		if cls == ir.Kw || cls == ir.Kb || cls == ir.Kh {
			return "%" + t.Reg32(int(r.Val))
		}
		return "%" + t.RegName(int(r.Val))
	case ir.RCon:
		return fmt.Sprintf("%d", f.Constants[r.Val].Val)
	case ir.RInt:
		return fmt.Sprintf("%d", int32(r.Val))
	case ir.RSym:
		idx := int(r.Val)
		if idx < len(t.CurrentGlobals) {
			return t.CurrentGlobals[idx]
		}
		return fmt.Sprintf("sym_%d", idx)
	case ir.RFrame:
		return fmt.Sprintf("-%d(%%rbp)", r.Val)
	case ir.RSlot:
		return fmt.Sprintf("-%d(%%rbp)", (r.Val+1)*8)
	case ir.RArg:
		return fmt.Sprintf("%d(%%rbp)", 16+r.Val)
	default:
		return fmt.Sprintf("ref_%d", r.Val)
	}
}

func (t *AMD64Target) addr(r ir.Ref, off int32) string {
	switch r.Kind {
	case ir.RReg:
		if int(off) == 0 {
			return "(" + t.formatRef(r, ir.Kl, nil) + ")"
		}
		return fmt.Sprintf("%d(%s)", off, t.formatRef(r, ir.Kl, nil))
	case ir.RFrame:
		return fmt.Sprintf("-%d(%%rbp)", int(r.Val)-int(off))
	case ir.RSlot:
		return fmt.Sprintf("-%d(%%rbp)", (int(r.Val)+1)*8-int(off))
	case ir.RArg:
		return fmt.Sprintf("%d(%%rbp)", 16+int(r.Val)+int(off))
	case ir.RSym:
		return fmt.Sprintf("%s(%%rip)", t.formatRef(r, ir.Kl, nil))
	default:
		t.fail("amd64: unsupported address %v", r.Kind)
		return "0(%rbp)"
	}
}

func (t *AMD64Target) immValue(r ir.Ref, f *ir.Function) int64 {
	if r.Kind == ir.RCon {
		return int64(f.Constants[r.Val].Val)
	}
	return int64(int32(r.Val))
}

func (t *AMD64Target) suffix(cls ir.Class) string {
	switch cls {
	case ir.Kw, ir.Kb, ir.Kh:
		return "l"
	case ir.Kl:
		return "q"
	case ir.Ks:
		return "ss"
	case ir.Kd:
		return "sd"
	default:
		return "q"
	}
}

func (t *AMD64Target) mov(cls ir.Class) string {
	switch cls {
	case ir.Kw:
		return "movl"
	case ir.Kl:
		return "movq"
	case ir.Ks:
		return "movss"
	case ir.Kd:
		return "movsd"
	default:
		return "movq"
	}
}

func (t *AMD64Target) emitData(d *ir.Data) {
	fmt.Fprintf(t.w(), ".data\n")
	if d.Exported {
		fmt.Fprintf(t.w(), ".globl %s\n", d.Label)
	}
	fmt.Fprintf(t.w(), ".p2align 3\n%s:\n", d.Label)
	for _, item := range d.Items {
		switch item.Type {
		case "b":
			if item.Label != "" {
				fmt.Fprintf(t.w(), "\t.byte %s\n", item.Label)
			} else if item.String != "" {
				fmt.Fprintf(t.w(), "\t.ascii %q\n", item.String)
			} else {
				fmt.Fprintf(t.w(), "\t.byte %d\n", item.Value)
			}
		case "h":
			fmt.Fprintf(t.w(), "\t.hword %d\n", item.Value)
		case "w", "s":
			fmt.Fprintf(t.w(), "\t.long %d\n", item.Value)
		case "l", "d":
			fmt.Fprintf(t.w(), "\t.quad %d\n", item.Value)
		case "z":
			fmt.Fprintf(t.w(), "\t.zero %d\n", item.Value)
		}
	}
}

func (t *AMD64Target) EmitData(d *ir.Data) {
	t.emitData(d)
}

func (t *AMD64Target) asmReg(r int) string { return "%" + t.RegName(r) }
