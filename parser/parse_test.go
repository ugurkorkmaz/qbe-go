package parser_test

import (
	"testing"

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
