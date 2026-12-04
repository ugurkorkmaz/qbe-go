// Package bench contains compile-time benchmarks for the backend pipeline.
// Runtime behavior is covered by the opt-in test harness in ../test.
package bench

import (
	"io"
	"os"
	"testing"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/codegen"
	"github.com/ugurkorkmaz/qbe-go/opt"
	"github.com/ugurkorkmaz/qbe-go/parser"
)

const gvnLoopSource = `
export function w $gvnloop(w %n) {
@start
	jmp @loop
@loop
	%i =w phi @start 0, @body %i1
	%s =w phi @start 0, @body %s1
	%c =w csltw %i, %n
	jnz %c, @body, @done
@body
	%a =w add %i, 1
	%b =w add %i, 1
	%x =w add %a, %b
	%s1 =w add %s, %x
	%i1 =w add %i, 1
	jmp @loop
@done
	ret %s
}
`

func readTest(tb testing.TB, name string) string {
	tb.Helper()
	data, err := os.ReadFile("../test/" + name)
	if err != nil {
		tb.Fatal(err)
	}
	return string(data)
}

// compileSource runs the same phases as the CLI and discards assembly.
func compileSource(tb testing.TB, source string) {
	tb.Helper()
	p := parser.NewParser(source)
	funcs := p.Parse()
	if err := p.Err(); err != nil {
		tb.Fatal(err)
	}
	target := &arm64.ARM64Target{Apple: true, Out: io.Discard}
	globals := p.GetGlobals()
	for _, f := range funcs {
		analysis.Prepare(f)
		target.Simplify(f)
		opt.GVN(f)
		opt.DCE(f)
		opt.CopyProp(f)
		opt.PhiElim(f)
		codegen.Spill(f, target)
		target.ABI0(f)
		codegen.NewRegAllocator(f, target).Allocate()
		if err := target.Emit(f, globals); err != nil {
			tb.Fatal(err)
		}
	}
}

func BenchmarkParseMandel(b *testing.B) {
	source := readTest(b, "mandel.ssa")
	b.SetBytes(int64(len(source)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p := parser.NewParser(source)
		_ = p.Parse()
	}
}

func BenchmarkCompileMandel(b *testing.B) {
	source := readTest(b, "mandel.ssa")
	b.SetBytes(int64(len(source)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		compileSource(b, source)
	}
}

func BenchmarkCompileSpill1(b *testing.B) {
	source := readTest(b, "spill1.ssa")
	b.SetBytes(int64(len(source)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		compileSource(b, source)
	}
}

func BenchmarkCompileGVNLoop(b *testing.B) {
	b.SetBytes(int64(len(gvnLoopSource)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		compileSource(b, gvnLoopSource)
	}
}
