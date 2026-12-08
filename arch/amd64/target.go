package amd64

import (
	"fmt"
	"io"
	"os"

	"github.com/ugurkorkmaz/qbe-go/ir"
)

// Scratch registers used only by the emitter. XMM14/XMM15 are not part of
// the allocatable register file and are never callee-saved on System V.
const (
	scratchGPR  = "%r11"
	scratchGPR2 = "%rax"
	scratchFPR  = "%xmm15"
	scratchFPR2 = "%xmm14"
)

type fpConstKey struct {
	val uint64
	cls ir.Class
}

type fpConst struct {
	label string
	val   uint64
	cls   ir.Class
}

// AMD64Target is the concrete Linux/System V AMD64 backend state. The zero
// value emits to stdout with debug directives disabled.
type AMD64Target struct {
	Out            io.Writer // assembly sink; stdout when nil
	currentGlobals []string  // globals list used to resolve RSym references
	Debug          bool      // emit .file/.loc source line directives
	SourceFile     string    // source path used by debug line directives
	err            error
	labelSeq       int
	fileEmitted    bool
	debugSeen      map[uint32]bool

	// Floating-point constants for the function currently being emitted.
	fpConsts map[fpConstKey]string
	fpOrder  []fpConst
	fpSeq    int

	// Symbol binding information for position-independent addressing.
	symLocal    map[string]bool
	symExported map[string]bool

	// Variadic state for the function currently being lowered.
	varargGP    int
	varargFP    int
	varargStack int
	varargSave  int
}

// Name returns the CLI target name.
func (t *AMD64Target) Name() string { return "amd64" }

func (t *AMD64Target) w() io.Writer {
	if t.Out != nil {
		return t.Out
	}
	return os.Stdout
}

// Simplify applies AMD64 address-folding peepholes.
func (t *AMD64Target) Simplify(f *ir.Function) { t.foldAddresses(f) }

func (t *AMD64Target) markSymbol(name string, exported bool) {
	if t.symLocal == nil {
		t.symLocal = make(map[string]bool)
		t.symExported = make(map[string]bool)
	}
	t.symLocal[name] = true
	if exported {
		t.symExported[name] = true
	}
}

func (t *AMD64Target) symbolNeedsGOT(name string) bool {
	if t.symExported[name] {
		return true
	}
	return !t.symLocal[name]
}

func (t *AMD64Target) emitSymAddr(dst, sym string) {
	if t.symbolNeedsGOT(sym) {
		fmt.Fprintf(t.w(), "\tmovq %s@GOTPCREL(%%rip), %s\n", sym, dst)
		return
	}
	fmt.Fprintf(t.w(), "\tleaq %s(%%rip), %s\n", sym, dst)
}

func (t *AMD64Target) fail(format string, args ...any) {
	if t.err == nil {
		t.err = fmt.Errorf(format, args...)
	}
}
