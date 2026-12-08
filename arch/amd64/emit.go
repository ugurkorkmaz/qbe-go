package amd64

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/internal/asmfmt"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// Emit writes one function as ELF/System V AMD64 assembly.
// Emit writes one function as ELF/System V assembly. globals maps RSym
// indexes to symbol names.
func (t *AMD64Target) Emit(f *ir.Function, globals []string) error {
	t.err = nil
	t.currentGlobals = globals
	t.fpConsts = make(map[fpConstKey]string)
	t.fpOrder = t.fpOrder[:0]
	t.fpSeq = 0
	t.markSymbol(f.Name, f.Exported)
	t.emitDebugFiles(f)
	pfx := ""
	fmt.Fprintf(t.w(), ".section .note.GNU-stack,\"\",@progbits\n")
	if f.Section != "" {
		fmt.Fprintln(t.w(), asmfmt.ELFSection(f.Section, f.SectionFlags))
	} else {
		fmt.Fprintf(t.w(), ".text\n")
	}
	if f.Exported {
		fmt.Fprintf(t.w(), ".globl %s%s\n", pfx, f.Name)
	}
	fmt.Fprintf(t.w(), ".type %s%s, @function\n", pfx, f.Name)
	fmt.Fprintf(t.w(), "%s%s:\n", pfx, f.Name)

	useFrame := needsFrame(f)
	stackSize := 0
	if useFrame {
		frameSize := (f.FrameSize + 15) &^ 15
		pad := 0
		if len(f.CalleeSaved)%2 != 0 {
			pad = 8
		}
		stackSize = frameSize + pad
		fmt.Fprintf(t.w(), "\tpushq %%rbp\n\tmovq %%rsp, %%rbp\n")
		if stackSize > 0 {
			fmt.Fprintf(t.w(), "\tsubq $%d, %%rsp\n", stackSize)
		}
		for _, reg := range f.CalleeSaved {
			fmt.Fprintf(t.w(), "\tpushq %s\n", t.asmReg(reg))
		}
	}

	canFuse := !hasCallOrTLS(f)
	for i, b := range f.Blocks {
		var fused *ir.Instruction
		if canFuse {
			fused = fusibleCmp(b)
			if fused != nil && regLiveAfter(b, int(fused.To.Val)) {
				fused = nil
			}
		}
		fmt.Fprintf(t.w(), ".L%s_%d:\n", f.Name, b.Id)
		for j := range b.Ins {
			if fused != nil && &b.Ins[j] == fused {
				continue
			}
			t.emitInstructionDebug(f, b.Ins[j])
			t.emitIns(b.Ins[j], f)
		}
		var next *ir.Block
		if i+1 < len(f.Blocks) {
			next = f.Blocks[i+1]
		}
		t.emitJumpDebug(f, b.Jmp)
		t.emitJump(b, f, next, stackSize, useFrame, fused)
	}
	fmt.Fprintf(t.w(), ".size %s%s, .-%s%s\n", pfx, f.Name, pfx, f.Name)
	if len(t.fpOrder) > 0 {
		fmt.Fprintf(t.w(), ".section .rodata\n")
		for _, c := range t.fpOrder {
			if c.cls == ir.Ks {
				fmt.Fprintf(t.w(), ".p2align 2\n%s:\n\t.long %d\n", c.label, uint32(c.val))
			} else {
				fmt.Fprintf(t.w(), ".p2align 3\n%s:\n\t.quad %d\n", c.label, c.val)
			}
		}
	}
	return t.err
}

func fusibleCmp(b *ir.Block) *ir.Instruction {
	if b.Jmp.Type != ir.Jjnz || b.Jmp.Arg.Kind != ir.RReg || b.Jmp.Arg.Val >= XMM0 || len(b.Ins) == 0 {
		return nil
	}
	last := &b.Ins[len(b.Ins)-1]
	if !isIntCmp(last.Op) || last.To.Kind != ir.RReg || last.To.Val != b.Jmp.Arg.Val {
		return nil
	}
	return last
}

func hasCallOrTLS(f *ir.Function) bool {
	for _, b := range f.Blocks {
		for _, ins := range b.Ins {
			if ins.Op == ir.Ocall || ins.Op == ir.Otlsaddr {
				return true
			}
		}
	}
	return false
}

// regLiveAfter reports whether a physical register can be read on a path
// leaving b before it is redefined. It is only used for functions without
// calls, so no clobber modeling is needed.
func regLiveAfter(b *ir.Block, reg int) bool {
	visited := make(map[*ir.Block]bool)
	var walk func(*ir.Block) bool
	walk = func(blk *ir.Block) bool {
		if blk == nil || visited[blk] {
			return false
		}
		visited[blk] = true
		for i := range blk.Ins {
			ins := &blk.Ins[i]
			for _, arg := range ins.Arg {
				if arg.Kind == ir.RReg && int(arg.Val) == reg {
					return true
				}
			}
			if ins.To.Kind == ir.RReg && int(ins.To.Val) == reg {
				return false
			}
		}
		if blk.Jmp.Arg.Kind == ir.RReg && int(blk.Jmp.Arg.Val) == reg {
			return true
		}
		if walk(blk.S1) {
			return true
		}
		if blk.S2 != blk.S1 && walk(blk.S2) {
			return true
		}
		return false
	}
	if walk(b.S1) {
		return true
	}
	return b.S2 != b.S1 && walk(b.S2)
}

func needsFrame(f *ir.Function) bool {
	if f.FrameSize != 0 || len(f.CalleeSaved) != 0 {
		return true
	}
	for _, b := range f.Blocks {
		for _, ins := range b.Ins {
			switch ins.Op {
			case ir.Ocall, ir.Oalloc4, ir.Oalloc8, ir.Oalloc16:
				return true
			}
			for _, arg := range ins.Arg {
				if arg.Kind == ir.RArg {
					return true
				}
			}
		}
		if b.Jmp.Arg.Kind == ir.RArg {
			return true
		}
	}
	return false
}

func (t *AMD64Target) emitEpilogue(f *ir.Function, stackSize int, useFrame bool) {
	if !useFrame {
		fmt.Fprintf(t.w(), "\tret\n")
		return
	}
	for i := len(f.CalleeSaved) - 1; i >= 0; i-- {
		fmt.Fprintf(t.w(), "\tpopq %s\n", t.asmReg(f.CalleeSaved[i]))
	}
	if stackSize > 0 {
		fmt.Fprintf(t.w(), "\taddq $%d, %%rsp\n", stackSize)
	}
	fmt.Fprintf(t.w(), "\tleave\n\tret\n")
}

func (t *AMD64Target) emitJump(b *ir.Block, f *ir.Function, next *ir.Block, stackSize int, useFrame bool, fused *ir.Instruction) {
	switch b.Jmp.Type {
	case ir.Jjmp:
		if b.S1 == nil {
			t.emitEpilogue(f, stackSize, useFrame)
			return
		}
		if b.S1 == next {
			return
		}
		fmt.Fprintf(t.w(), "\tjmp .L%s_%d\n", f.Name, b.S1.Id)
	case ir.Jjnz:
		if fused != nil {
			t.emitIntCmpJump(*fused, f, b, next)
			return
		}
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
		t.emitEpilogue(f, stackSize, useFrame)
	case ir.Jhlt:
		fmt.Fprintf(t.w(), "\tud2\n")
	case ir.Jretc:
		t.fail("amd64: aggregate returns are not supported")
	default:
		t.fail("amd64: unsupported terminator %v", b.Jmp.Type)
	}
}

// dataLabel formats a symbol reference with an optional byte offset.
func dataLabel(pfx string, item ir.DataItem) string {
	label := pfx + item.Label
	if item.Value != 0 {
		label += fmt.Sprintf("%+d", item.Value)
	}
	return label
}

func (t *AMD64Target) emitData(d *ir.Data) {
	if d.Common {
		size, _ := d.CommonSize()
		align := d.Align
		if align == 0 {
			align = 8
		}
		fmt.Fprintf(t.w(), ".comm %s,%d,%d\n", d.Label, size, align)
		return
	}
	if d.Section != "" {
		fmt.Fprintln(t.w(), asmfmt.ELFSection(d.Section, d.SectionFlags))
	} else if d.Thread {
		fmt.Fprintf(t.w(), ".section .tdata,\"awT\",@progbits\n")
	} else {
		fmt.Fprintf(t.w(), ".data\n")
	}
	if d.Exported {
		fmt.Fprintf(t.w(), ".globl %s\n", d.Label)
	}
	if d.Thread {
		fmt.Fprintf(t.w(), ".type %s, @tls_object\n", d.Label)
	}
	fmt.Fprintf(t.w(), "%s\n%s:\n", asmfmt.Align(d.Align), d.Label)
	for _, item := range d.Items {
		switch item.Type {
		case "b":
			if item.Label != "" {
				fmt.Fprintf(t.w(), "\t.byte %s\n", dataLabel("", item))
			} else if item.IsString || item.String != "" {
				fmt.Fprintf(t.w(), "\t.ascii %s\n", asmfmt.QuoteString(item.String))
			} else {
				fmt.Fprintf(t.w(), "\t.byte %d\n", item.Value)
			}
		case "h":
			if item.Label != "" {
				fmt.Fprintf(t.w(), "\t.hword %s\n", dataLabel("", item))
			} else {
				fmt.Fprintf(t.w(), "\t.hword %d\n", item.Value)
			}
		case "w", "s":
			if item.Label != "" {
				fmt.Fprintf(t.w(), "\t.long %s\n", dataLabel("", item))
			} else {
				fmt.Fprintf(t.w(), "\t.long %d\n", item.Value)
			}
		case "l", "d":
			if item.Label != "" {
				fmt.Fprintf(t.w(), "\t.quad %s\n", dataLabel("", item))
			} else {
				fmt.Fprintf(t.w(), "\t.quad %d\n", item.Value)
			}
		case "z":
			fmt.Fprintf(t.w(), "\t.zero %d\n", item.Value)
		}
	}
}

// EmitData writes one global data object as ELF assembly.
func (t *AMD64Target) EmitData(d *ir.Data) {
	t.markSymbol(d.Label, d.Exported || d.Common)
	t.emitData(d)
}
