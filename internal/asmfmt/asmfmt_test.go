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
