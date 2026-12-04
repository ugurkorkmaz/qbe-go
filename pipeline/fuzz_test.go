package pipeline_test

import (
	"io"
	"testing"

	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/pipeline"
)

// FuzzCompileSSA feeds arbitrary source through parsing, SSA analyses,
// optimization, spilling, ABI lowering, register allocation, and emission.
// Parse or compile errors are valid outcomes; panics are not.
func FuzzCompileSSA(f *testing.F) {
	seeds := []string{
		`export function w $add(w %a, w %b) {
@start
	%c =w add %a, %b
	ret %c
}`,
		`export function w $sum(w %n) {
@start
	jmp @loop
@loop
	%i =w phi @start 0, @body %i1
	%s =w phi @start 0, @body %s1
	%c =w csltw %i, %n
	jnz %c, @body, @done
@body
	%s1 =w add %s, %i
	%i1 =w add %i, 1
	jmp @loop
@done
	ret %s
}`,
		`export data $msg = { b "hello", b 0 }
export function w $main() {
@start
	%p =l $msg
	ret 0
}`,
		`function w $broken( {`,
	}
	for _, seed := range seeds {
		f.Add([]byte(seed))
	}

	f.Fuzz(func(t *testing.T, input []byte) {
		target := &arm64.ARM64Target{Apple: true, Out: io.Discard}
		_ = pipeline.CompileSSA(input, target)
	})
}
