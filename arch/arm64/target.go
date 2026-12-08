package arm64

import (
	"io"
	"os"

	"github.com/ugurkorkmaz/qbe-go/ir"
)

// ARM64Target is the concrete backend state.
//
// Apple selects Mach-O emission and Apple's variadic conventions. The zero
// value emits Linux ELF/AAPCS64 assembly.
type ARM64Target struct {
	Apple      bool      // select Mach-O and Apple's variadic conventions
	Debug      bool      // emit .file/.loc source line directives
	SourceFile string    // source path used by debug line directives
	Out        io.Writer // assembly sink; stdout when nil

	currentGlobals   []string        // globals list used to resolve RSym references
	pendingCmp       *ir.Instruction // comparison delayed for branch fusion
	blitSeq          uint32          // unique labels for inline blit loops
	fileEmitted      bool            // .file directive has been written
	debugSeen        map[uint32]bool // emitted dbgfile ids
	stackNoteEmitted bool            // ELF .note.GNU-stack has been written
	varargSaveDist   int             // distance to AAPCS64 register save area
	varargGP         int             // GP registers consumed by named parameters
	varargFP         int             // FP registers consumed by named parameters
	err              error           // first unsupported-opcode/data error

	// Symbol binding information for position-independent addressing.
	symLocal    map[string]bool
	symExported map[string]bool
}

// w returns the configured output or stdout.
func (t *ARM64Target) w() io.Writer {
	if t.Out != nil {
		return t.Out
	}
	return os.Stdout
}

// Name returns the CLI target name: "arm64_apple" for Apple mode and
// "arm64" for Linux ELF mode.
func (t *ARM64Target) Name() string {
	if t.Apple {
		return "arm64_apple"
	}
	return "arm64"
}

// symPrefix returns the global symbol prefix: Mach-O adds an underscore.
func (t *ARM64Target) symPrefix() string {
	if t.Apple {
		return "_"
	}
	return ""
}

// labelPrefix returns the local-label prefix used by each object format.
func (t *ARM64Target) labelPrefix() string {
	if t.Apple {
		return "L"
	}
	return ".L"
}

// DefineSymbol implements arch.SymbolDefiner so code emission can choose
// direct or GOT-based addressing before functions are emitted.
func (t *ARM64Target) DefineSymbol(name string, exported bool) {
	t.markSymbol(name, exported)
}

// markSymbol records a symbol defined in this translation unit. Names are
// stored in their final assembly spelling, including the Mach-O prefix.
func (t *ARM64Target) markSymbol(name string, exported bool) {
	if t.symLocal == nil {
		t.symLocal = make(map[string]bool)
		t.symExported = make(map[string]bool)
	}
	name = t.symPrefix() + name
	t.symLocal[name] = true
	if exported {
		t.symExported[name] = true
	}
}

// symbolNeedsGOT reports whether address materialization must go through the
// global offset table. Exported symbols may be interposed, and symbols not
// defined in this translation unit may live in another object or library.
func (t *ARM64Target) symbolNeedsGOT(name string) bool {
	if t.symExported[name] {
		return true
	}
	return !t.symLocal[name]
}
