package ir_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/ugurkorkmaz/qbe-go/builder"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

func TestDump(t *testing.T) {
	b := builder.NewBuilder("dump")
	b.Block("start")
	a := b.Param(ir.Kw, "a")
	b.Ret(ir.Kw, b.Add(ir.Kw, a, b.Con(1)))
	f := b.Build()

	var out bytes.Buffer
	ir.Dump(&out, f)
	text := out.String()
	for _, want := range []string{"function dump", "@start", "add", "ret"} {
		if !strings.Contains(text, want) {
			t.Fatalf("dumped IR is missing %q:\n%s", want, text)
		}
	}
}
