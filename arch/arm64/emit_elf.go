package arm64

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/internal/asmfmt"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// emitELFStackNote marks the ELF stack as non-executable. GNU ld warns when
// this note is missing, and some hardened toolchains reject such objects.
func (t *ARM64Target) emitELFStackNote() {
	if t.Apple || t.stackNoteEmitted {
		return
	}
	fmt.Fprintf(t.w(), ".section .note.GNU-stack,\"\",%%progbits\n")
	t.stackNoteEmitted = true
}

// emitELFSymAddr materializes a global symbol address using ELF relocations.
func (t *ARM64Target) emitELFSymAddr(reg, sym string, got bool) {
	if got {
		fmt.Fprintf(t.w(), "\tadrp %s, :got:%s\n", reg, sym)
		fmt.Fprintf(t.w(), "\tldr %s, [%s, :got_lo12:%s]\n", reg, reg, sym)
		return
	}
	fmt.Fprintf(t.w(), "\tadrp %s, %s\n", reg, sym)
	fmt.Fprintf(t.w(), "\tadd %s, %s, :lo12:%s\n", reg, reg, sym)
}

// emitELFTlsAddr loads a thread-local address with the initial-exec model.
// The GOT holds the module-relative offset; adding the thread pointer yields
// this thread's address.
func (t *ARM64Target) emitELFTlsAddr(ins ir.Instruction, f *ir.Function) {
	sym := t.formatRef(ins.Arg[0], ir.Kl, f)
	dst := t.formatRef(ins.To, ir.Kl, f)
	fmt.Fprintf(t.w(), "\tadrp x0, :gottprel:%s\n", sym)
	fmt.Fprintf(t.w(), "\tldr x0, [x0, :gottprel_lo12:%s]\n", sym)
	fmt.Fprintf(t.w(), "\tmrs x1, tpidr_el0\n")
	fmt.Fprintf(t.w(), "\tadd x0, x1, x0\n")
	if dst != "x0" {
		fmt.Fprintf(t.w(), "\tmov %s, x0\n", dst)
	}
}

// emitELFData writes one global object with ELF section metadata. Thread-local
// objects use .tdata and the %tls_object symbol type.
func (t *ARM64Target) emitELFData(d *ir.Data) {
	pfx := t.symPrefix()
	if d.Common {
		size, _ := d.CommonSize()
		align := d.Align
		if align == 0 {
			align = 8
		}
		fmt.Fprintf(t.w(), ".comm %s%s,%d,%d\n", pfx, d.Label, size, align)
		return
	}
	if d.Thread {
		if d.Section != "" {
			fmt.Fprintln(t.w(), asmfmt.ELFSection(d.Section, d.SectionFlags))
		} else {
			fmt.Fprintf(t.w(), ".section .tdata,\"awT\",%%progbits\n")
		}
		if d.Exported {
			fmt.Fprintf(t.w(), ".globl %s%s\n", pfx, d.Label)
		}
		fmt.Fprintf(t.w(), ".type %s%s, %%tls_object\n", pfx, d.Label)
		fmt.Fprintf(t.w(), "%s\n", asmfmt.Align(d.Align))
		fmt.Fprintf(t.w(), "%s%s:\n", pfx, d.Label)
		t.emitDataItems(d.Items, pfx)
		fmt.Fprintf(t.w(), ".size %s%s, .-%s%s\n", pfx, d.Label, pfx, d.Label)
		return
	}

	if d.Section != "" {
		fmt.Fprintln(t.w(), asmfmt.ELFSection(d.Section, d.SectionFlags))
	} else {
		fmt.Fprintf(t.w(), ".data\n")
	}
	if d.Exported {
		fmt.Fprintf(t.w(), ".globl %s%s\n", pfx, d.Label)
	}
	fmt.Fprintf(t.w(), ".type %s%s, %%object\n", pfx, d.Label)
	fmt.Fprintf(t.w(), "%s\n", asmfmt.Align(d.Align))
	fmt.Fprintf(t.w(), "%s%s:\n", pfx, d.Label)
	t.emitDataItems(d.Items, pfx)
	fmt.Fprintf(t.w(), ".size %s%s, .-%s%s\n", pfx, d.Label, pfx, d.Label)
}
