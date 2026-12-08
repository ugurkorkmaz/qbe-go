package asmfmt

import "testing"

func TestQuoteString(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"hello", `"hello"`},
		{"a\nb\x00c", `"a\012b\000c"`},
		{"\\\"", `"\\\""`},
		{"\x80\xff", `"\200\377"`},
	}
	for _, tt := range tests {
		if got := QuoteString(tt.in); got != tt.want {
			t.Errorf("QuoteString(%q) = %s, want %s", tt.in, got, tt.want)
		}
	}
}

func TestELFSectionAndAlign(t *testing.T) {
	if got := ELFSection(".text.main", "ax"); got != `.section ".text.main","ax"` {
		t.Fatalf("section = %s", got)
	}
	if got := Align(0); got != ".p2align 3" {
		t.Fatalf("default align = %s", got)
	}
	if got := Align(16); got != ".p2align 4" {
		t.Fatalf("align 16 = %s", got)
	}
}

func TestFileAndLocDirectives(t *testing.T) {
	if got := FileDirective(1, "source.c"); got != `.file 1 "source.c"` {
		t.Fatalf("file directive = %s", got)
	}
	if got := LocDirective(1, 10, 0); got != ".loc 1 10" {
		t.Fatalf("loc directive = %s", got)
	}
	if got := LocDirective(1, 10, 5); got != ".loc 1 10 5" {
		t.Fatalf("loc directive = %s", got)
	}
}
