package amd64

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/ir"
)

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

	frameSize := (f.FrameSize + 15) &^ 15
	pad := 0
	if len(f.CalleeSaved)%2 != 0 {
		pad = 8
	}
	stackSize := frameSize + pad
	fmt.Fprintf(t.w(), "\tpushq %%rbp\n\tmovq %%rsp, %%rbp\n")
	if stackSize > 0 {
		fmt.Fprintf(t.w(), "\tsubq $%d, %%rsp\n", stackSize)
	}
	for _, reg := range f.CalleeSaved {
		fmt.Fprintf(t.w(), "\tpushq %s\n", t.asmReg(reg))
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
		t.emitJump(b, f, next, stackSize)
	}
	fmt.Fprintf(t.w(), ".size %s%s, .-%s%s\n", pfx, f.Name, pfx, f.Name)
	return t.err
}

func (t *AMD64Target) emitEpilogue(f *ir.Function, stackSize int) {
	for i := len(f.CalleeSaved) - 1; i >= 0; i-- {
		fmt.Fprintf(t.w(), "\tpopq %s\n", t.asmReg(f.CalleeSaved[i]))
	}
	if stackSize > 0 {
		fmt.Fprintf(t.w(), "\taddq $%d, %%rsp\n", stackSize)
	}
	fmt.Fprintf(t.w(), "\tleave\n\tret\n")
}

func (t *AMD64Target) emitJump(b *ir.Block, f *ir.Function, next *ir.Block, stackSize int) {
	switch b.Jmp.Type {
	case ir.Jjmp:
		if b.S1 == nil {
			t.emitEpilogue(f, stackSize)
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
		t.emitEpilogue(f, stackSize)
	case ir.Jretc:
		t.fail("amd64: aggregate returns are not supported")
	default:
		t.fail("amd64: unsupported terminator %v", b.Jmp.Type)
	}
}

func (t *AMD64Target) emitData(d *ir.Data) {
	if d.Thread {
		fmt.Fprintf(t.w(), ".section .tdata,\"awT\",@progbits\n")
		if d.Exported {
			fmt.Fprintf(t.w(), ".globl %s\n", d.Label)
		}
		fmt.Fprintf(t.w(), ".type %s, @tls_object\n", d.Label)
	} else {
		fmt.Fprintf(t.w(), ".data\n")
		if d.Exported {
			fmt.Fprintf(t.w(), ".globl %s\n", d.Label)
		}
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
