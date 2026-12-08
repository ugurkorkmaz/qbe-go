package parser_test

import (
	"testing"

	"github.com/ugurkorkmaz/qbe-go/ir"
	"github.com/ugurkorkmaz/qbe-go/parser"
)

func TestParseRejectsEmptyFunction(t *testing.T) {
	p := parser.NewParser("function w $empty() {}")
	p.Parse()
	if p.Err() == nil {
		t.Fatal("expected an error for a function without blocks")
	}
}

// TestParseSimple parses one arithmetic function and checks the basic
// function/block structure.
func TestParseSimple(t *testing.T) {
	input := `
export function w $add(w %a, w %b) {
@start
	%c =w add %a, %b
	ret %c
}
`
	p := parser.NewParser(input)
	funcs := p.Parse()

	if len(funcs) != 1 {
		t.Fatalf("Expected 1 function, got %d", len(funcs))
	}

	f := funcs[0]
	if f.Name != "add" {
		t.Errorf("Expected function name 'add', got %q", f.Name)
	}

	if len(f.Blocks) != 1 {
		t.Errorf("Expected 1 block, got %d", len(f.Blocks))
	}
}

// TestParseAggregateTypes checks nested type layout, field offsets, and an
// aggregate function return type.
func TestParseAggregateTypes(t *testing.T) {
	input := `
type :inner = align 4 { w 3 }
type :outer = align 4 { b 1, :inner 1 }

export function :outer $t() {
@start
	ret $s
}
`
	p := parser.NewParser(input)
	funcs := p.Parse()
	if err := p.Err(); err != nil {
		t.Fatal(err)
	}
	if len(funcs) != 1 {
		t.Fatalf("expected 1 function, got %d", len(funcs))
	}
	f := funcs[0]
	if f.RetTy != 1 {
		t.Fatalf("expected aggregate return type 1, got %d", f.RetTy)
	}
	if len(f.Types) != 2 {
		t.Fatalf("expected 2 types, got %d", len(f.Types))
	}

	inner := f.Types[0]
	if inner.Size != 12 || inner.Align != 4 {
		t.Errorf("inner type: size=%d align=%d", inner.Size, inner.Align)
	}
	outer := f.Types[1]
	if outer.Size != 16 || outer.Align != 4 {
		t.Errorf("outer type: size=%d align=%d", outer.Size, outer.Align)
	}
	if len(outer.Fields) != 2 {
		t.Fatalf("outer fields: %d", len(outer.Fields))
	}
	if outer.Fields[1].Offset != 4 {
		t.Errorf("nested field offset: %d", outer.Fields[1].Offset)
	}
	if outer.Fields[1].Len != 0 || outer.Fields[1].Count != 1 {
		t.Errorf("nested field ref: len=%d count=%d", outer.Fields[1].Len, outer.Fields[1].Count)
	}
}

func TestParseExternRefs(t *testing.T) {
	input := `
data $msg = { b "ok", b 0 }
export function w $main() {
@start
	%r =w call extern $puts(l $msg)
	%p =l add thread extern $tls, 0
	%v =w load %p
	ret %v
}
`
	p := parser.NewParser(input)
	funcs := p.Parse()
	if err := p.Err(); err != nil {
		t.Fatal(err)
	}
	if len(funcs) != 1 {
		t.Fatalf("expected 1 function, got %d", len(funcs))
	}
}

func TestParseCprocStyleInput(t *testing.T) {
	input := `
type :va_list = align 8 { 32 }
thread export data $t = align 4 { w 1, }
export data $"x" = align 8 { l $a + 4, h 1 2 3, s s_0.5, d d_-0, b "a\012\000", }
export function $"g"() {
@start
	hlt
}
`
	p := parser.NewParser(input)
	funcs := p.Parse()
	if err := p.Err(); err != nil {
		t.Fatal(err)
	}
	if len(funcs) != 1 || funcs[0].Name != "g" {
		t.Fatalf("unexpected functions: %+v", funcs)
	}
	if got := funcs[0].Types[0].Size; got != 32 {
		t.Fatalf("dark type size = %d, want 32", got)
	}
	data := p.GetData()
	if len(data) != 2 {
		t.Fatalf("expected 2 data objects, got %d", len(data))
	}
	x := data[1]
	if x.Label != "x" || !x.Exported {
		t.Fatalf("unexpected data label: %+v", x)
	}
	if len(x.Items) != 7 {
		t.Fatalf("expected 7 data items, got %d", len(x.Items))
	}
	if x.Items[0].Label != "a" || x.Items[0].Value != 4 {
		t.Fatalf("address item = %+v", x.Items[0])
	}
	if !x.Items[6].IsString || x.Items[6].String != "a\n\x00" {
		t.Fatalf("string item = %+v", x.Items[6])
	}
}

func TestParseHarecStyleInput(t *testing.T) {
	input := `
dbgfile "/tmp/functions.ha"
section ".text.add_u8" "ax" export
function ub $add_u8(w %a, w %b) {
@start
	dbgloc 12, 7
	ret %a
}
section ".data.strings"
data $message = align 16 { b "hare", b 0 }
`
	p := parser.NewParser(input)
	funcs := p.Parse()
	if err := p.Err(); err != nil {
		t.Fatal(err)
	}
	if len(funcs) != 1 {
		t.Fatalf("expected 1 function, got %d", len(funcs))
	}
	f := funcs[0]
	if f.Name != "add_u8" || !f.Exported {
		t.Fatalf("function %q exported=%v", f.Name, f.Exported)
	}
	if f.Section != ".text.add_u8" || f.SectionFlags != "ax" {
		t.Fatalf("section=%q flags=%q", f.Section, f.SectionFlags)
	}
	if f.RetCls != ir.Kw {
		t.Fatalf("sub-word return class = %v, want Kw", f.RetCls)
	}
	if len(f.DebugFiles) != 1 || f.DebugFiles[0] != "/tmp/functions.ha" {
		t.Fatalf("debug files = %v", f.DebugFiles)
	}
	if got := f.Blocks[0].Jmp.Debug; got.File != 1 || got.Line != 12 || got.Column != 7 {
		t.Fatalf("jump debug loc = %+v", got)
	}
	data := p.GetData()
	if len(data) != 1 || data[0].Section != ".data.strings" || data[0].Align != 16 {
		t.Fatalf("unexpected data: %+v", data)
	}
}

func TestParseCommonData(t *testing.T) {
	p := parser.NewParser(`common data $zero = align 16 { z 32 }`)
	p.Parse()
	if err := p.Err(); err != nil {
		t.Fatal(err)
	}
	data := p.GetData()
	if len(data) != 1 || !data[0].Common || data[0].Align != 16 {
		t.Fatalf("unexpected data: %+v", data)
	}
	if size, ok := data[0].CommonSize(); !ok || size != 32 {
		t.Fatalf("common size = %d, ok=%v", size, ok)
	}
}

func TestParseCommonDataRejectsInitializedBytes(t *testing.T) {
	p := parser.NewParser(`common data $bad = { w 1 }`)
	p.Parse()
	if p.Err() == nil {
		t.Fatal("expected initialized common data to fail")
	}
}
