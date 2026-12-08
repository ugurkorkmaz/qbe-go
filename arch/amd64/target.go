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

// AMD64Target is the concrete AMD64 backend state.
type AMD64Target struct {
	Out            io.Writer
	CurrentGlobals []string
	err            error
	labelSeq       int

	// Floating-point constants for the function currently being emitted.
	fpConsts map[fpConstKey]string
	fpOrder  []fpConst
	fpSeq    int

	// Variadic state for the function currently being lowered.
	varargGP    int
	varargFP    int
	varargStack int
	varargSave  int
}

func (t *AMD64Target) Name() string { return "amd64" }

func (t *AMD64Target) w() io.Writer {
	if t.Out != nil {
		return t.Out
	}
	return os.Stdout
}

// Simplify applies AMD64 address-folding peepholes.
func (t *AMD64Target) Simplify(f *ir.Function) { t.foldAddresses(f) }

func (t *AMD64Target) fail(format string, args ...any) {
	if t.err == nil {
		t.err = fmt.Errorf(format, args...)
	}
}
