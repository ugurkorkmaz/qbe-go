package parser_test

import (
	"testing"

	"github.com/ugurkorkmaz/qbe-go/parser"
)

// FuzzParse checks that arbitrary input cannot panic the parser. Syntax errors
// are valid fuzz outcomes; a successful parse must leave the accessors usable.
func FuzzParse(f *testing.F) {
	seeds := []string{
		`export function w $add(w %a, w %b) {
@start
	%c =w add %a, %b
	ret %c
}`,
		`export data $msg = { b "hello", b 0 }`,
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
		`type :pair = { w, w }
export function :pair $mk(w %a, w %b) {
@start
	%p =l alloc8 8
	storew %a, %p
	%q =l add %p, 4
	storew %b, %q
	ret %p
}`,
		`export function w $loopalloc(w %n) {
@start
	%p =l alloc4 4
	storew 0, %p
	jmp @loop
@loop
	%i =w phi @start 0, @body %i1
	%c =w csltw %i, %n
	jnz %c, @body, @done
@body
	%v =w load %p
	%v1 =w add %v, 1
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
	storel 1, %a
	blit %a, %b, 8
	%r =w load %b
	ret %r
}`,
		`export function w $broken( {`,
		`data $table = { w 1, w 2, w 3 }`,
	}
	for _, seed := range seeds {
		f.Add([]byte(seed))
	}

	f.Fuzz(func(t *testing.T, input []byte) {
		p := parser.NewParser(string(input))
		funcs := p.Parse()
		if err := p.Err(); err != nil {
			return
		}

		// The parser must leave its accessors in a usable state after a
		// successful parse.
		_ = p.GetData()
		_ = p.GetGlobals()
		for _, fn := range funcs {
			if fn == nil {
				t.Fatal("parser returned a nil function without an error")
			}
		}
	})
}
