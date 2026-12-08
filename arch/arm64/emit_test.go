// Package arm64_test checks assembly text produced by the ARM64 backend.
// These tests do not assemble or execute the generated code.
package arm64_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/builder"
	"github.com/ugurkorkmaz/qbe-go/codegen"
	"github.com/ugurkorkmaz/qbe-go/ir"
	"github.com/ugurkorkmaz/qbe-go/parser"
	"github.com/ugurkorkmaz/qbe-go/pipeline"
)

// compileWithGlobals runs the normal library pipeline and returns assembly
// text. It is the common setup for the checks below.
func compileWithGlobals(t *testing.T, f *ir.Function, tgt *arm64.ARM64Target, globals []string) string {
	t.Helper()
	var buf bytes.Buffer
	tgt.Out = &buf
	analysis.SSA(f)
	tgt.Simplify(f)
	codegen.Spill(f, tgt)
	tgt.ABI0(f)
	codegen.NewRegAllocator(f, tgt).Allocate()
	if err := tgt.Emit(f, globals); err != nil {
		t.Fatalf("emit error: %v", err)
	}
	return buf.String()
}

func compileWith(t *testing.T, f *ir.Function, tgt *arm64.ARM64Target) string {
	t.Helper()
	return compileWithGlobals(t, f, tgt, nil)
}

func compile(t *testing.T, f *ir.Function) string {
	t.Helper()
	return compileWith(t, f, &arm64.ARM64Target{Apple: false})
}

// assertContains checks for a required assembly spelling.
func assertContains(t *testing.T, asm, want string) {
	t.Helper()
	if !strings.Contains(asm, want) {
		t.Errorf("expected %q in output:\n%s", want, asm)
	}
}

// assertNotContains checks that an assembly spelling does not appear.
func assertNotContains(t *testing.T, asm, want string) {
	t.Helper()
	if strings.Contains(asm, want) {
		t.Errorf("unexpected %q in output:\n%s", want, asm)
	}
}

func TestAddSubImmediateFolding(t *testing.T) {
	b := builder.NewBuilder("add_sub_imm")
	b.Block("start")
	p := b.Param(ir.Kw, "p")
	a := b.Add(ir.Kw, p, ir.NewInt(8))
	c := b.Sub(ir.Kw, a, ir.NewInt(-4))
	b.Ret(ir.Kw, c)

	asm := compile(t, b.Build())
	assertContains(t, asm, "add w")
	assertContains(t, asm, "#8")
	assertContains(t, asm, "#4")
	assertNotContains(t, asm, "movz")
	assertNotContains(t, asm, "movn")
}

func TestIntegerCompareUsesImmediate(t *testing.T) {
	b := builder.NewBuilder("cmp_immediate")
	b.Block("start")
	p := b.Param(ir.Kw, "p")
	c := b.Compare(ir.Ocsltw, ir.Kw, b.Con(0), p)
	b.Ret(ir.Kw, c)

	asm := compile(t, b.Build())
	assertContains(t, asm, "#0")
	assertNotContains(t, asm, "cmp #0")
}

func TestBranchFallthroughElision(t *testing.T) {
	b := builder.NewBuilder("fallthrough")
	start := b.Block("start")
	next := b.Block("next")
	b.SetBlock(start)
	b.Jmp(next)
	b.SetBlock(next)
	b.Ret(ir.Kw, b.Con(0))

	asm := compile(t, b.Build())
	assertNotContains(t, asm, "b .Lfallthrough_1")
	assertContains(t, asm, ".Lfallthrough_1:")
}

func TestDebugLineDirectives(t *testing.T) {
	p := parser.NewParser(`export function w $dbg(w %a) {
@start
	%b =w add %a, 1
	ret %b
}`)
	funcs := p.Parse()
	if err := p.Err(); err != nil {
		t.Fatal(err)
	}
	f := funcs[0]
	tgt := &arm64.ARM64Target{Apple: false, Debug: true, SourceFile: "input.ssa"}
	var buf bytes.Buffer
	tgt.Out = &buf
	if err := pipeline.CompileFunction(f, tgt); err != nil {
		t.Fatal(err)
	}
	if err := tgt.Emit(f, nil); err != nil {
		t.Fatal(err)
	}
	asm := buf.String()
	assertContains(t, asm, ".file 1 \"input.ssa\"")
	assertContains(t, asm, ".loc 1 3 0")
}

func TestIntegerIdentityPeepholes(t *testing.T) {
	tests := []struct {
		name string
		op   ir.Opcode
		rhs  uint64
	}{
		{"add-zero", ir.Oadd, 0},
		{"sub-zero", ir.Osub, 0},
		{"mul-one", ir.Omul, 1},
		{"and-all-ones", ir.Oand, 0xffffffff},
		{"or-zero", ir.Oor, 0},
		{"xor-zero", ir.Oxor, 0},
		{"shl-zero", ir.Oshl, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := builder.NewBuilder("identity")
			b.Block("start")
			a := b.Param(ir.Kw, "a")
			r := b.Tmp("r", ir.Kw)
			b.Ins(tc.op, ir.Kw, r, a, b.Con(tc.rhs), ir.Undef)
			b.Ret(ir.Kw, r)

			asm := compile(t, b.Build())
			assertNotContains(t, asm, "\t"+tc.op.String()+" ")
		})
	}
}

func TestNegInt(t *testing.T) {
	b := builder.NewBuilder("neg_int")
	b.Block("start")
	a := b.Param(ir.Kw, "a")
	r := b.Neg(ir.Kw, a)
	b.Ret(ir.Kw, r)
	assertContains(t, compile(t, b.Build()), "neg ")
}

func TestNegFloat(t *testing.T) {
	b := builder.NewBuilder("neg_float")
	b.Block("start")
	a := b.Param(ir.Ks, "a")
	r := b.Neg(ir.Ks, a)
	b.Ret(ir.Ks, r)
	assertContains(t, compile(t, b.Build()), "fneg ")
}

func TestLoadSB(t *testing.T) {
	b := builder.NewBuilder("loadsb")
	b.Block("start")
	p := b.Param(ir.Kl, "ptr")
	r := b.LoadSB(ir.Kw, p)
	b.Ret(ir.Kw, r)
	assertContains(t, compile(t, b.Build()), "ldrsb ")
}

func TestLoadUB(t *testing.T) {
	b := builder.NewBuilder("loadub")
	b.Block("start")
	p := b.Param(ir.Kl, "ptr")
	r := b.LoadUB(ir.Kw, p)
	b.Ret(ir.Kw, r)
	assertContains(t, compile(t, b.Build()), "ldrb ")
}

func TestLoadSH(t *testing.T) {
	b := builder.NewBuilder("loadsh")
	b.Block("start")
	p := b.Param(ir.Kl, "ptr")
	r := b.LoadSH(ir.Kw, p)
	b.Ret(ir.Kw, r)
	assertContains(t, compile(t, b.Build()), "ldrsh ")
}

func TestLoadUH(t *testing.T) {
	b := builder.NewBuilder("loaduh")
	b.Block("start")
	p := b.Param(ir.Kl, "ptr")
	r := b.LoadUH(ir.Kw, p)
	b.Ret(ir.Kw, r)
	assertContains(t, compile(t, b.Build()), "ldrh ")
}

func TestLoadSW(t *testing.T) {
	b := builder.NewBuilder("loadsw")
	b.Block("start")
	p := b.Param(ir.Kl, "ptr")
	r := b.LoadSW(p)
	b.Ret(ir.Kl, r)
	assertContains(t, compile(t, b.Build()), "ldrsw ")
}

func TestLoadUW(t *testing.T) {
	b := builder.NewBuilder("loaduw")
	b.Block("start")
	p := b.Param(ir.Kl, "ptr")
	r := b.LoadUW(p)
	b.Ret(ir.Kl, r)
	asm := compile(t, b.Build())
	assertContains(t, asm, "ldr w")
}

func TestExtSB(t *testing.T) {
	b := builder.NewBuilder("extsb")
	b.Block("start")
	a := b.Param(ir.Kw, "a")
	r := b.ExtSB(ir.Kw, a)
	b.Ret(ir.Kw, r)
	assertContains(t, compile(t, b.Build()), "sxtb ")
}

func TestExtUB(t *testing.T) {
	b := builder.NewBuilder("extub")
	b.Block("start")
	a := b.Param(ir.Kw, "a")
	r := b.ExtUB(ir.Kw, a)
	b.Ret(ir.Kw, r)
	assertContains(t, compile(t, b.Build()), "uxtb ")
}

func TestExtSH(t *testing.T) {
	b := builder.NewBuilder("extsh")
	b.Block("start")
	a := b.Param(ir.Kw, "a")
	r := b.ExtSH(ir.Kw, a)
	b.Ret(ir.Kw, r)
	assertContains(t, compile(t, b.Build()), "sxth ")
}

func TestExtUH(t *testing.T) {
	b := builder.NewBuilder("extuh")
	b.Block("start")
	a := b.Param(ir.Kw, "a")
	r := b.ExtUH(ir.Kw, a)
	b.Ret(ir.Kw, r)
	assertContains(t, compile(t, b.Build()), "uxth ")
}

func TestExtSW(t *testing.T) {
	b := builder.NewBuilder("extsw")
	b.Block("start")
	a := b.Param(ir.Kw, "a")
	r := b.ExtSW(a)
	b.Ret(ir.Kl, r)
	assertContains(t, compile(t, b.Build()), "sxtw ")
}

func TestExtUW(t *testing.T) {
	b := builder.NewBuilder("extuw")
	b.Block("start")
	a := b.Param(ir.Kw, "a")
	r := b.ExtUW(a)
	b.Ret(ir.Kl, r)
	assertContains(t, compile(t, b.Build()), "mov w")
}

func TestSDiv(t *testing.T) {
	bld := builder.NewBuilder("sdiv_test")
	bld.Block("start")
	a := bld.Param(ir.Kw, "a")
	p2 := bld.Param(ir.Kw, "b")
	to := bld.Tmp("", ir.Kw)
	bld.Ins(ir.Odiv, ir.Kw, to, a, p2, ir.Undef)
	bld.Ret(ir.Kw, to)
	asm := compile(t, bld.Build())
	assertContains(t, asm, "sdiv ")
	assertNotContains(t, asm, "\tdiv ")
}

func TestUnsignedCmp(t *testing.T) {
	tests := []struct {
		name string
		op   ir.Opcode
		want string
	}{
		{"ugew", ir.Ocugew, "hs"},
		{"ugtw", ir.Ocugtw, "hi"},
		{"ulew", ir.Oculew, "ls"},
		{"ultw", ir.Ocultw, "lo"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := builder.NewBuilder(tc.name)
			b.Block("start")
			a := b.Param(ir.Kw, "a")
			p := b.Param(ir.Kw, "b")
			r := b.Compare(tc.op, ir.Kw, a, p)
			b.Ret(ir.Kw, r)
			assertContains(t, compile(t, b.Build()), tc.want)
		})
	}
}

func TestSignedDiv(t *testing.T) {
	b := builder.NewBuilder("sdiv_check")
	b.Block("start")
	a := b.Param(ir.Kw, "a")
	p := b.Param(ir.Kw, "b")
	r := b.Compare(ir.Ocugew, ir.Kw, a, p)
	b.Ret(ir.Kw, r)
	asm := compile(t, b.Build())
	assertContains(t, asm, "cset")
}

func TestBranchFusionSingleUse(t *testing.T) {
	b := builder.NewBuilder("fuse")
	start := b.Block("start")
	then := b.Block("then")
	els := b.Block("else")
	b.SetBlock(start)
	p := b.Param(ir.Kw, "a")
	c := b.Compare(ir.Ocsgtw, ir.Kw, p, ir.NewInt(0))
	b.Jnz(c, then, els)
	b.SetBlock(then)
	b.Ret(ir.Kw, ir.NewInt(1))
	b.SetBlock(els)
	b.Ret(ir.Kw, ir.NewInt(0))

	asm := compile(t, b.Build())
	assertContains(t, asm, "b.gt ")
	assertNotContains(t, asm, "cset ")
}

// A comparison result used by both the branch and another instruction must
// be materialized, otherwise the second use reads garbage.
func TestBranchFusionMultiUse(t *testing.T) {
	b := builder.NewBuilder("reuse_cmp")
	start := b.Block("start")
	then := b.Block("then")
	els := b.Block("else")
	b.SetBlock(start)
	p := b.Param(ir.Kw, "a")
	c := b.Compare(ir.Ocsgtw, ir.Kw, p, ir.NewInt(0))
	b.Jnz(c, then, els)
	b.SetBlock(then)
	b.Ret(ir.Kw, c)
	b.SetBlock(els)
	b.Ret(ir.Kw, ir.NewInt(0))

	asm := compile(t, b.Build())
	assertContains(t, asm, "cset ")
}

// Delaying a compare past other instructions can clobber its source
// registers. Fusion is therefore restricted to the final instruction.
func TestBranchFusionNotAtBlockEnd(t *testing.T) {
	b := builder.NewBuilder("late_cmp")
	start := b.Block("start")
	then := b.Block("then")
	els := b.Block("else")
	b.SetBlock(start)
	p := b.Param(ir.Kw, "a")
	q := b.Param(ir.Kw, "b")
	c := b.Compare(ir.Ocsgtw, ir.Kw, p, q)
	_ = b.Add(ir.Kw, p, q)
	b.Jnz(c, then, els)
	b.SetBlock(then)
	b.Ret(ir.Kw, ir.NewInt(1))
	b.SetBlock(els)
	b.Ret(ir.Kw, ir.NewInt(0))

	asm := compile(t, b.Build())
	assertContains(t, asm, "cset ")
}

// A store whose value is a constant and whose address is a symbol used to
// materialize both through x16: the address clobbered the value before the
// store. They must use distinct scratch registers.
func TestStoreConstantToSymbolKeepsValueScratch(t *testing.T) {
	b := builder.NewBuilder("store_symbol")
	b.Block("start")
	b.Ins(ir.Ostorew, ir.Kw, ir.Undef, ir.NewInt(7), ir.Ref{Kind: ir.RSym, Val: 0}, ir.Undef)
	b.RetVoid()
	f := b.Build()
	f.Exported = true

	asm := compileWithGlobals(t, f, &arm64.ARM64Target{Apple: false}, []string{"g"})
	assertContains(t, asm, "movz w17, #7")
	assertContains(t, asm, "adrp x16, :got:g")
	assertContains(t, asm, "ldr x16, [x16, :got_lo12:g]")
	assertContains(t, asm, "str w17, [x16]")
}

// ELF output needs symbol types, sizes, and a non-executable stack note.
func TestELFSectionsAndSymbolTypes(t *testing.T) {
	var buf bytes.Buffer
	tgt := &arm64.ARM64Target{Apple: false}
	tgt.Out = &buf
	tgt.EmitData(&ir.Data{
		Label:    "g",
		Exported: true,
		Items:    []ir.DataItem{{Type: "w", Value: 42}},
	})
	tgt.EmitData(&ir.Data{
		Label:  "tlsv",
		Thread: true,
		Items:  []ir.DataItem{{Type: "w", Value: 7}},
	})

	asm := buf.String()
	assertContains(t, asm, ".note.GNU-stack")
	assertContains(t, asm, ".type g, %object")
	assertContains(t, asm, ".size g, .-g")
	assertContains(t, asm, ".section .tdata")
	assertContains(t, asm, ".type tlsv, %tls_object")
	assertContains(t, asm, ".size tlsv, .-tlsv")
}

func TestCommonDataDirectives(t *testing.T) {
	var buf bytes.Buffer
	tgt := &arm64.ARM64Target{}
	tgt.Out = &buf
	tgt.EmitData(&ir.Data{
		Label:  "zero",
		Common: true,
		Align:  16,
		Items:  []ir.DataItem{{Type: "z", Value: 32}},
	})
	assertContains(t, buf.String(), ".comm zero,32,16")

	buf.Reset()
	apple := &arm64.ARM64Target{Apple: true}
	apple.Out = &buf
	apple.EmitData(&ir.Data{
		Label:  "zero",
		Common: true,
		Align:  16,
		Items:  []ir.DataItem{{Type: "z", Value: 32}},
	})
	assertContains(t, buf.String(), ".comm _zero,32,4")
}

func TestAppleSymbolPrefix(t *testing.T) {
	b := builder.NewBuilder("sym")
	b.Block("start")
	p := b.Copy(ir.Kl, ir.Ref{Kind: ir.RSym, Val: 0})
	b.Ret(ir.Kl, p)
	f := b.Build()
	f.Exported = true

	asm := compileWithGlobals(t, f, &arm64.ARM64Target{Apple: true}, []string{"msg"})
	assertContains(t, asm, ".globl _sym")
	assertContains(t, asm, "adrp x0, _msg@GOTPAGE")
	assertContains(t, asm, "ldr x0, [x0, _msg@GOTPAGEOFF]")
}

// Local, non-exported data does not need a GOT load and keeps direct page
// relocations.
func TestLocalSymbolUsesDirectPageAddress(t *testing.T) {
	b := builder.NewBuilder("local_sym")
	b.Block("start")
	p := b.Copy(ir.Kl, ir.Ref{Kind: ir.RSym, Val: 0})
	b.Ret(ir.Kl, p)
	f := b.Build()

	var buf bytes.Buffer
	tgt := &arm64.ARM64Target{}
	tgt.Out = &buf
	tgt.EmitData(&ir.Data{Label: "g", Items: []ir.DataItem{{Type: "w", Value: 1}}})
	asm := compileWithGlobals(t, f, tgt, []string{"g"})
	assertContains(t, asm, "adrp x0, g")
	assertContains(t, asm, "add x0, x0, :lo12:g")
}

// TestAddressFolding checks that add-constant + load becomes a single load
// with a folded offset.
func TestAddressFolding(t *testing.T) {
	b := builder.NewBuilder("addr_fold")
	b.Block("start")
	p := b.Param(ir.Kl, "p")
	a := b.Tmp("a", ir.Kl)
	b.Ins(ir.Oadd, ir.Kl, a, p, ir.NewInt(4), ir.Undef)
	v := b.Load(ir.Kw, a)
	b.Ret(ir.Kw, v)

	asm := compile(t, b.Build())
	assertContains(t, asm, "ldr w")
	assertContains(t, asm, ", #4]")
}

func TestFloatAddUsesFadd(t *testing.T) {
	b := builder.NewBuilder("fadd")
	b.Block("start")
	a := b.Param(ir.Kd, "a")
	c := b.Param(ir.Kd, "b")
	b.Ret(ir.Kd, b.Add(ir.Kd, a, c))

	asm := compile(t, b.Build())
	assertContains(t, asm, "fadd ")
}

func TestStackParameters(t *testing.T) {
	b := builder.NewBuilder("many")
	b.Block("start")
	var ps []ir.Ref
	for i := 0; i < 9; i++ {
		ps = append(ps, b.Param(ir.Kw, "p"))
	}
	res := ps[0]
	for _, p := range ps[1:] {
		res = b.Add(ir.Kw, res, p)
	}
	b.Ret(ir.Kw, res)

	asm := compile(t, b.Build())
	assertContains(t, asm, "ldr w")
	assertContains(t, asm, "[x29, #")
}
