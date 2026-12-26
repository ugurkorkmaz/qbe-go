// Package bench contains compile-time benchmarks for the backend pipeline.
// Runtime behavior is covered by the opt-in test harness in the parent test package.
package bench

import (
	"io"
	"os"
	"testing"

	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/parser"
	"github.com/ugurkorkmaz/qbe-go/pipeline"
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
	data, err := os.ReadFile("../" + name)
	if err != nil {
		tb.Fatal(err)
	}
	return string(data)
}

// compileSource runs the same phases as the CLI and discards assembly.
func compileSource(tb testing.TB, source string) {
	tb.Helper()
	target := &arm64.ARM64Target{Apple: true, Out: io.Discard}
	if err := pipeline.CompileSSA([]byte(source), target); err != nil {
		tb.Fatal(err)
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

func BenchmarkCompileBF99(b *testing.B) {
	source := readTest(b, "_bf99.ssa")
	b.SetBytes(int64(len(source)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		compileSource(b, source)
	}
}

func BenchmarkCompileBFMandel(b *testing.B) {
	source := readTest(b, "_bfmandel.ssa")
	b.SetBytes(int64(len(source)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		compileSource(b, source)
	}
}
