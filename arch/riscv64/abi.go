package riscv64

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// ABI0 lowers the scalar integer subset of the RISC-V calling convention.
//
// Supported: integer scalar parameters, call arguments, and integer scalar
// returns, all in a0-a7 (x10-x17) and a0 respectively, plus direct calls.
//
// Not supported yet: stack arguments (more than eight), floating-point
// values, aggregates, variadic calls, and environment parameters. These are
// recorded and reported by Emit instead of being lowered incorrectly.
func (t *RISCV64Target) ABI0(f *ir.Function) {
	t.abiErr = nil
	nparam := 0
	for _, b := range f.Blocks {
		t.lowerBlock(b, &nparam)
	}
	analysis.Liveness(f)
}

// lowerBlock rewrites one block's parameters, calls, and integer returns.
func (t *RISCV64Target) lowerBlock(b *ir.Block, nparam *int) {
	var out, pending []ir.Instruction
	for _, ins := range b.Ins {
		switch ins.Op {
		case ir.Opar:
			if ins.Cls.IsFloat() || *nparam >= len(paramGPR) {
				t.unsupportedABI("only integer register parameters are supported")
				out = append(out, ins)
				continue
			}
			out = append(out, copyIns(ins.Cls, ins.To, ir.PhysicalReg(paramGPR[*nparam])))
			*nparam++
		case ir.Oparc, ir.Opare, ir.Oargc, ir.Oarge, ir.Oargv:
			t.unsupportedABI("aggregate, environment, and variadic arguments are not supported")
		case ir.Oarg:
			pending = append(pending, ins)
		case ir.Ocall:
			out = t.lowerCall(out, pending, ins)
			pending = nil
		default:
			out = append(out, ins)
		}
	}
	if len(pending) != 0 {
		t.unsupportedABI("call argument without a following call")
	}
	t.lowerReturn(b, &out)
	b.Ins = out
}

// lowerCall copies scalar arguments into a0-a7, emits the call with its
// result detached, and copies the result out of a0.
func (t *RISCV64Target) lowerCall(out []ir.Instruction, args []ir.Instruction, call ir.Instruction) []ir.Instruction {
	if len(args) > len(paramGPR) {
		t.unsupportedABI("more than eight call arguments are not supported")
		return append(out, call)
	}
	for i, a := range args {
		if a.Cls.IsFloat() {
			t.unsupportedABI("floating-point call arguments are not supported")
			continue
		}
		out = append(out, copyIns(a.Cls, ir.PhysicalReg(paramGPR[i]), a.Arg[0]))
	}
	to, cls := call.To, call.Cls
	call.To = ir.Undef
	call.Arg[1] = ir.Undef
	call.Cls = ir.Kx
	out = append(out, call)
	if !to.IsUndef() {
		out = append(out, copyIns(cls, to, ir.PhysicalReg(X10)))
	}
	return out
}

// lowerReturn moves an integer return value into a0 and turns the block into
// a plain jump, which the emitter lowers to the epilogue. Other return kinds
// are recorded as unsupported.
func (t *RISCV64Target) lowerReturn(b *ir.Block, out *[]ir.Instruction) {
	switch b.Jmp.Type {
	case ir.Jretw, ir.Jretl:
		*out = append(*out, copyIns(b.Jmp.Type.Class(), ir.PhysicalReg(X10), b.Jmp.Arg))
		b.Jmp.Type = ir.Jjmp
		b.Jmp.Arg = ir.Undef
	case ir.Jrets, ir.Jretd, ir.Jretc:
		t.unsupportedABI("floating-point and aggregate returns are not supported")
	}
}

// unsupportedABI records the first unsupported calling-convention shape.
func (t *RISCV64Target) unsupportedABI(msg string) {
	if t.abiErr == nil {
		t.abiErr = fmt.Errorf("riscv64: %s", msg)
	}
}

// copyIns builds a plain copy instruction.
func copyIns(cls ir.Class, to, from ir.Ref) ir.Instruction {
	return ir.Instruction{Op: ir.Ocopy, Cls: cls, To: to, Arg: [3]ir.Ref{from, ir.Undef, ir.Undef}}
}
