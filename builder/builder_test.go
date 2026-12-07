package builder

import (
	"testing"

	"github.com/ugurkorkmaz/qbe-go/ir"
)

// A return must clear successors left by an earlier jump or fallthrough.
func TestReturnClearsSuccessors(t *testing.T) {
	b := NewBuilder("ret_clears_edges")
	a := b.Block("a")
	target := b.Block("b")
	b.SetBlock(a)
	b.Jmp(target)
	b.SetBlock(a)
	b.RetVoid()

	if a.S1 != nil || a.S2 != nil {
		t.Fatalf("return kept stale successors: S1=%v S2=%v", a.S1, a.S2)
	}

	b.SetBlock(a)
	b.Jnz(ir.NewInt(1), target, target)
	b.SetBlock(a)
	b.Ret(ir.Kw, ir.NewInt(0))
	if a.S1 != nil || a.S2 != nil {
		t.Fatalf("ret kept stale successors: S1=%v S2=%v", a.S1, a.S2)
	}
}
