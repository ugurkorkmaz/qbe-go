package arm64

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/internal/asmfmt"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// emitMachOSymAddr materializes a global symbol address with Mach-O page
// relocations. External and interposable symbols need a GOT load; local
// symbols can use a direct page-relative address.
func (t *ARM64Target) emitMachOSymAddr(reg, sym string, got bool) {
	if got {
		fmt.Fprintf(t.w(), "\tadrp %s, %s@GOTPAGE\n", reg, sym)
		fmt.Fprintf(t.w(), "\tldr %s, [%s, %s@GOTPAGEOFF]\n", reg, reg, sym)
		return
	}
	fmt.Fprintf(t.w(), "\tadrp %s, %s@PAGE\n", reg, sym)
	fmt.Fprintf(t.w(), "\tadd %s, %s, %s@PAGEOFF\n", reg, reg, sym)
}

// emitMachOTlsAddr loads a thread-local address through a Mach-O TLS
// descriptor. The bootstrap call clobbers caller-saved registers; spill marks
// live values across Otlsaddr so this sequence is safe.
func (t *ARM64Target) emitMachOTlsAddr(ins ir.Instruction, f *ir.Function) {
	sym := t.formatRef(ins.Arg[0], ir.Kl, f)
	dst := t.formatRef(ins.To, ir.Kl, f)
	fmt.Fprintf(t.w(), "\tadrp x0, %s@TLVPPAGE\n", sym)
	fmt.Fprintf(t.w(), "\tldr x0, [x0, %s@TLVPPAGEOFF]\n", sym)
	fmt.Fprintf(t.w(), "\tldr x8, [x0]\n")
	fmt.Fprintf(t.w(), "\tblr x8\n")
	if dst != "x0" {
		fmt.Fprintf(t.w(), "\tmov %s, x0\n", dst)
	}
}

// emitMachOData writes one global object with Mach-O sections. Thread-local
// data needs an initial-data section and a descriptor:
//
//	__DATA,__thread_data  -> the initial value, labeled sym$tlv$init
//	__DATA,__thread_vars  -> a descriptor { __tlv_bootstrap, 0, init }
//
// @TLVPPAGE resolves the descriptor when code takes the variable's address.
func (t *ARM64Target) emitMachOData(d *ir.Data) {
	pfx := t.symPrefix()
	if d.Common {
		size, _ := d.CommonSize()
		align := d.Align
		if align == 0 {
			align = 8
		}
		fmt.Fprintf(t.w(), ".comm %s%s,%d,%d\n", pfx, d.Label, size, asmfmt.AlignLog2(align))
		return
	}
	if d.Thread {
		fmt.Fprintf(t.w(), ".section __DATA,__thread_vars,thread_local_variables\n")
		fmt.Fprintf(t.w(), ".globl %s%s\n", pfx, d.Label)
		fmt.Fprintf(t.w(), "%s%s:\n", pfx, d.Label)
		fmt.Fprintf(t.w(), "\t.quad __tlv_bootstrap\n")
		fmt.Fprintf(t.w(), "\t.quad 0\n")
		fmt.Fprintf(t.w(), "\t.quad %s%s$tlv$init\n", pfx, d.Label)
		fmt.Fprintf(t.w(), ".section __DATA,__thread_data,thread_local_regular\n")
		fmt.Fprintf(t.w(), "%s\n", asmfmt.Align(d.Align))
		fmt.Fprintf(t.w(), "%s%s$tlv$init:\n", pfx, d.Label)
		t.emitDataItems(d.Items, pfx)
		return
	}

	fmt.Fprintf(t.w(), ".data\n")
	if d.Exported {
		fmt.Fprintf(t.w(), ".globl %s%s\n", pfx, d.Label)
	}
	fmt.Fprintf(t.w(), "%s\n", asmfmt.Align(d.Align))
	fmt.Fprintf(t.w(), "%s%s:\n", pfx, d.Label)
	t.emitDataItems(d.Items, pfx)
}
