package pipeline_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/pipeline"
)

func TestCompileSSA(t *testing.T) {
	var out bytes.Buffer
	target := &arm64.ARM64Target{Apple: true, Out: &out}

	err := pipeline.CompileSSA([]byte(`
export function w $add(w %a, w %b) {
@start
	%c =w add %a, %b
	ret %c
}
`), target)
	if err != nil {
		t.Fatal(err)
	}
	asm := out.String()
	if !strings.Contains(asm, "_add:") || !strings.Contains(asm, "ret") {
		t.Fatalf("unexpected assembly:\n%s", asm)
	}
}

func TestCompileSSARejectsEmptyInput(t *testing.T) {
	target := &arm64.ARM64Target{Apple: true, Out: &bytes.Buffer{}}
	if err := pipeline.CompileSSA([]byte("# only a comment\n"), target); err == nil {
		t.Fatal("expected an error for input with no functions or data")
	}
}

func TestCompileSSARejectsParseErrors(t *testing.T) {
	target := &arm64.ARM64Target{Apple: true, Out: &bytes.Buffer{}}
	if err := pipeline.CompileSSA([]byte("function w $broken( {"), target); err == nil {
		t.Fatal("expected a parse error")
	}
}
