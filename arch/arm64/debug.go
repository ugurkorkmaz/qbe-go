package arm64

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/internal/asmfmt"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

func (t *ARM64Target) emitDebugFiles(f *ir.Function) {
	if len(f.DebugFiles) > 0 {
		if t.debugSeen == nil {
			t.debugSeen = make(map[uint32]bool)
		}
		for i, path := range f.DebugFiles {
			id := uint32(i + 1)
			if t.debugSeen[id] {
				continue
			}
			fmt.Fprintf(t.w(), "%s\n", asmfmt.FileDirective(id, path))
			t.debugSeen[id] = true
		}
		return
	}
	if t.Debug && !t.fileEmitted && t.SourceFile != "" {
		fmt.Fprintf(t.w(), "%s\n", asmfmt.FileDirective(1, t.SourceFile))
		t.fileEmitted = true
	}
}

func (t *ARM64Target) emitInstructionDebug(f *ir.Function, ins ir.Instruction) {
	if ins.Debug.File != 0 {
		fmt.Fprintf(t.w(), "\t%s\n", asmfmt.LocDirective(ins.Debug.File, ins.Debug.Line, ins.Debug.Column))
		return
	}
	if len(f.DebugFiles) == 0 && t.Debug && t.fileEmitted && ins.Line != 0 {
		fmt.Fprintf(t.w(), "\t.loc 1 %d 0\n", ins.Line)
	}
}

func (t *ARM64Target) emitJumpDebug(f *ir.Function, j ir.Jump) {
	if j.Debug.File != 0 {
		fmt.Fprintf(t.w(), "\t%s\n", asmfmt.LocDirective(j.Debug.File, j.Debug.Line, j.Debug.Column))
	}
}
