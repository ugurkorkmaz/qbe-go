package opt_test

import (
	"testing"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/builder"
	"github.com/ugurkorkmaz/qbe-go/ir"
	"github.com/ugurkorkmaz/qbe-go/opt"
	"github.com/ugurkorkmaz/qbe-go/parser"
)

func parseOne(t *testing.T, source string) *ir.Function {
	t.Helper()
	p := parser.NewParser(source)
	funcs := p.Parse()
	if err := p.Err(); err != nil {
		t.Fatal(err)
	}
	if len(funcs) != 1 {
		t.Fatalf("expected one function, got %d", len(funcs))
	}
	analysis.Prepare(funcs[0])
	return funcs[0]
}

func TestLowerBlitsNonOverlapping(t *testing.T) {
	b := builder.NewBuilder("blit_nonoverlap")
	b.Block("start")
	src := b.Tmp("src", ir.Kl)
	dst := b.Tmp("dst", ir.Kl)
	b.Ins(ir.Oalloc8, ir.Kl, src, b.Con(16), ir.Undef, ir.Undef)
	b.Ins(ir.Oalloc8, ir.Kl, dst, b.Con(16), ir.Undef, ir.Undef)
	b.Ins(ir.Oblit, ir.Kx, ir.Undef, src, dst, b.Con(8))
	b.Ret(ir.Kw, b.Con(0))

	f := b.Build()
	analysis.SSA(f)
	if !opt.LowerBlits(f) {
		t.Fatal("expected a non-overlapping blit to lower")
	}
	if countOps(f, ir.Oblit) != 0 {
		t.Fatal("blit survived lowering")
	}
	if countOps(f, ir.Oload) == 0 || countOps(f, ir.Ostorel) == 0 {
		t.Fatal("expected an explicit load/store pair")
	}
}

func TestLowerBlitsOverlapping(t *testing.T) {
	b := builder.NewBuilder("blit_overlap")
	b.Block("start")
	src := b.Tmp("src", ir.Kl)
	dst := b.Add(ir.Kl, src, b.Con(4))
	b.Ins(ir.Oalloc8, ir.Kl, src, b.Con(16), ir.Undef, ir.Undef)
	b.Ins(ir.Oblit, ir.Kx, ir.Undef, src, dst, b.Con(8))
	b.Ret(ir.Kw, b.Con(0))

	f := b.Build()
	analysis.SSA(f)
	if opt.LowerBlits(f) {
		t.Fatal("overlapping blit should keep its memmove semantics")
	}
	if countOps(f, ir.Oblit) != 1 {
		t.Fatal("overlapping blit was removed")
	}
}

func TestFoldConstantMemoryAcrossBlocks(t *testing.T) {
	f := parseOne(t, `
export function w $f() {
@start
	%p =l alloc4 4
	storew 7, %p
	jmp @next
@next
	%x =w load %p
	ret %x
}
`)
	if !opt.FoldConstantMemory(f) {
		t.Fatal("expected the load to fold to a constant")
	}
	if countOps(f, ir.Oload) != 0 {
		t.Fatal("load survived constant-memory folding")
	}
}

func TestSplitBlockLocalDefs(t *testing.T) {
	f := parseOne(t, `
export function w $f(w %a) {
@start
	%x =w add %a, 1
	%y =w add %x, 1
	%x =w add %y, 1
	%z =w add %x, 1
	ret %z
}
`)
	if analysis.IsSSA(f) {
		t.Fatal("test input should start non-SSA")
	}
	if !opt.SplitBlockLocalDefs(f) {
		t.Fatal("expected block-local definitions to split")
	}
	if !analysis.IsSSA(f) {
		t.Fatal("split did not produce SSA")
	}
}
