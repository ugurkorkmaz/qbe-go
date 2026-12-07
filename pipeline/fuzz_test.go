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
		`export function w $main() {
@start
	%p =l alloc4 4
	storew 0, %p
	jmp @loop
@loop
	%i =w phi @start 0, @body %i1
	%c =w csltw %i, 8
	jnz %c, @body, @done
@body
	%v =w load %p
	%v1 =w add %v, 3
	storew %v1, %p
	%i1 =w add %i, 1
	jmp @loop
@done
	%r =w load %p
	ret %r
}`,
		`export function w $main() {
@start
	%a =l alloc8 16
	%b =l alloc8 16
	storew 123, %a
	blit %a, %b, 4
	%r =w load %b
	ret %r
}`,
		`function w $bump(l %p, w %d) {
@start
	%v =w load %p
	%n =w add %v, %d
	storew %n, %p
	ret %n
}
export function w $main() {
@start
	%p =l alloc4 4
	storew 1, %p
	%a =w call $bump(l %p, w 2)
	ret %a
}`,
		`function w $broken( {`,
	}
	for _, seed := range seeds {
		f.Add([]byte(seed))
	}

	f.Fuzz(func(t *testing.T, input []byte) {
		// Fuzz both emitter conventions. Both modes only generate assembly
		// here, so this works on any host architecture.
		for _, apple := range []bool{true, false} {
			target := &arm64.ARM64Target{Apple: apple, Out: io.Discard}
			_ = pipeline.CompileSSA(input, target)
		}
	})
}
