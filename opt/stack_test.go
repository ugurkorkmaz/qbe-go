package opt_test

import (
	"testing"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/builder"
	"github.com/ugurkorkmaz/qbe-go/ir"
	"github.com/ugurkorkmaz/qbe-go/opt"
	"github.com/ugurkorkmaz/qbe-go/parser"
)

func countOps(f *ir.Function, op ir.Opcode) int {
	n := 0
	for _, b := range f.Blocks {
		for _, ins := range b.Ins {
			if ins.Op == op {
				n++
			}
		}
	}
	return n
}

// TestPromoteAllocScalar replaces a one-field allocation with a copy value.
func TestPromoteAllocScalar(t *testing.T) {
	b := builder.NewBuilder("promote_scalar")
	b.Block("start")
	p := b.Tmp("p", ir.Kl)
	b.Ins(ir.Oalloc8, ir.Kl, p, b.Con(16), ir.Undef, ir.Undef)
	b.Ins(ir.Ostorew, ir.Kw, ir.Undef, b.Con(7), p, ir.Undef)
	v := b.Load(ir.Kw, p)
	b.Ret(ir.Kw, v)

	f := b.Build()
	analysis.SSA(f)
	if !opt.PromoteAllocs(f) {
		t.Fatal("expected the allocation to be promoted")
	}
	if countOps(f, ir.Oalloc8) != 0 || countOps(f, ir.Oload) != 0 || countOps(f, ir.Ostorew) != 0 {
		t.Fatalf("allocation or memory operation survived promotion")
	}
	if !analysis.IsSSA(f) {
		t.Fatal("promotion left the function non-SSA")
	}
}

// TestPromoteAllocLoop checks that definite initialization and loop-carried
// values are handled by SSA construction after promotion.
func TestPromoteAllocLoop(t *testing.T) {
	const source = `
export function w $sum(w %n) {
@start
	%p =l alloc4 4
	storew 0, %p
	jmp @loop
@loop
	%i =w phi @start 0, @loop %i1
	%x =w load %p
	%y =w add %x, 1
	storew %y, %p
	%i1 =w add %i, 1
	%c =w csltw %i1, %n
	jnz %c, @loop, @done
@done
	%z =w load %p
	ret %z
}
`
	p := parser.NewParser(source)
	funcs := p.Parse()
	if err := p.Err(); err != nil {
		t.Fatal(err)
	}
	f := funcs[0]
	analysis.Prepare(f)
	if !opt.PromoteAllocs(f) {
		t.Fatal("expected the loop allocation to be promoted")
	}
	if countOps(f, ir.Oalloc4) != 0 || countOps(f, ir.Oload) != 0 || countOps(f, ir.Ostorew) != 0 {
		t.Fatalf("allocation or memory operation survived promotion")
	}
	if !analysis.IsSSA(f) {
		t.Fatal("promotion left the function non-SSA")
	}
	if err := analysis.VerifyFunction(f); err != nil {
		t.Fatal(err)
	}
}

// TestPromoteAllocEscape ensures that an allocation whose address is stored
// elsewhere is not promoted.
func TestPromoteAllocEscape(t *testing.T) {
	b := builder.NewBuilder("promote_escape")
	b.Block("start")
	p := b.Tmp("p", ir.Kl)
	dst := b.Param(ir.Kl, "dst")
	b.Ins(ir.Oalloc8, ir.Kl, p, b.Con(16), ir.Undef, ir.Undef)
	b.Ins(ir.Ostorel, ir.Kl, ir.Undef, p, dst, ir.Undef)
	b.Ret(ir.Kl, b.Con(0))

	f := b.Build()
	analysis.SSA(f)
	if opt.PromoteAllocs(f) {
		t.Fatal("escaping allocation should not be promoted")
	}
	if countOps(f, ir.Oalloc8) != 1 {
		t.Fatal("escaping allocation was removed")
	}
}
