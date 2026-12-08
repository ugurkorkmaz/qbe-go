package ir

import (
	"fmt"
	"io"
)

// Dump writes a human-readable representation of f in QBE-like syntax.
//
// The output is intended for debugging the compiler pipeline, not for
// round-tripping through the parser. Physical registers, frame slots, and
// internal opcodes are printed with their internal names.
func Dump(w io.Writer, f *Function) {
	if f == nil {
		fmt.Fprintln(w, "<nil function>")
		return
	}
	if f.Exported {
		fmt.Fprint(w, "export ")
	}
	fmt.Fprintf(w, "function %s {\n", f.Name)
	if f.RetTy >= 0 {
		fmt.Fprintf(w, "  ; returns type %d\n", f.RetTy)
	} else if !f.RetVoid {
		fmt.Fprintf(w, "  ; returns %s\n", f.RetCls)
	}
	for _, b := range f.Blocks {
		fmt.Fprintf(w, "@%s\n", b.Name)
		for _, p := range b.Phis {
			fmt.Fprintf(w, "  %s =%s phi", p.To, p.Cls)
			for i, arg := range p.Args {
				if i < len(p.Blks) {
					fmt.Fprintf(w, " @%s %s,", p.Blks[i].Name, arg)
				}
			}
			fmt.Fprintln(w)
		}
		for _, ins := range b.Ins {
			dumpInstruction(w, ins)
		}
		dumpJump(w, b)
	}
	fmt.Fprintln(w, "}")
}

func dumpInstruction(w io.Writer, ins Instruction) {
	if ins.Op == Onop {
		fmt.Fprintln(w, "  ; nop")
		return
	}
	fmt.Fprint(w, "  ")
	if !ins.To.IsUndef() {
		fmt.Fprintf(w, "%s =%s ", ins.To, ins.Cls)
	}
	fmt.Fprintf(w, "%s", ins.Op)
	for _, arg := range ins.Arg {
		if arg.IsUndef() {
			continue
		}
		fmt.Fprintf(w, " %s", arg)
	}
	if ins.Off != 0 {
		fmt.Fprintf(w, " off=%d", ins.Off)
	}
	fmt.Fprintln(w)
}

func dumpJump(w io.Writer, b *Block) {
	j := b.Jmp
	switch j.Type {
	case Jjmp:
		if b.S1 != nil {
			fmt.Fprintf(w, "  jmp @%s\n", b.S1.Name)
		} else {
			fmt.Fprintln(w, "  ret")
		}
	case Jjnz:
		fmt.Fprintf(w, "  jnz %s, @%s, @%s\n", j.Arg, blockName(b.S1), blockName(b.S2))
	case Jret:
		fmt.Fprintln(w, "  ret")
	case Jretw, Jretl, Jrets, Jretd, Jretc:
		fmt.Fprintf(w, "  ret %s\n", j.Arg)
	case Jhlt:
		fmt.Fprintln(w, "  hlt")
	default:
		fmt.Fprintln(w, "  ; no terminator")
	}
}

func blockName(b *Block) string {
	if b == nil {
		return "<nil>"
	}
	return b.Name
}
