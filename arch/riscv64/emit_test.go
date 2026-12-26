package riscv64

import (
	"bytes"
	"strings"
	"testing"

	"github.com/ugurkorkmaz/qbe-go/pipeline"
)

// smokeSSA mirrors the RV64 smoke fixture in test/cproc: scalar call,
// arithmetic, and a conditional branch.
const smokeSSA = `
function w $smoke_pick(w %x) {
@start
	%z =w ceqw %x, 0
	jnz %z, @zero, @nonzero
@zero
	ret 7
@nonzero
	%r =w mul %x, 3
	ret %r
}

export function w $main() {
@start
	%s =w call $smoke_pick(w 42)
	ret %s
}
`

// TestEmitSmokeLabelsResolve checks that the staged RV64 emitter compiles the
// smoke subset and that every branch target is a label it defines.
func TestEmitSmokeLabelsResolve(t *testing.T) {
	var buf bytes.Buffer
	target := &RISCV64Target{Out: &buf}
	if err := pipeline.CompileSSA([]byte(smokeSSA), target); err != nil {
		t.Fatalf("compile: %v", err)
	}
	asm := buf.String()

	defined := map[string]bool{}
	var refs []string
	for _, line := range strings.Split(asm, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasSuffix(line, ":") {
			defined[strings.TrimSuffix(line, ":")] = true
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "j":
			refs = append(refs, fields[1])
		case "bne", "beq":
			refs = append(refs, fields[len(fields)-1])
		}
	}
	if len(refs) == 0 {
		t.Fatalf("expected branches in output:\n%s", asm)
	}
	for _, ref := range refs {
		if !defined[ref] {
			t.Errorf("branch target %q is not defined\n%s", ref, asm)
		}
	}
	if !strings.Contains(asm, "\tcall smoke_pick\n") {
		t.Errorf("expected direct call to smoke_pick:\n%s", asm)
	}
	if !strings.Contains(asm, "\tmulw ") {
		t.Errorf("expected word multiply:\n%s", asm)
	}
}

// TestEmitRejectsUnsupportedABI checks that unsupported ABI shapes are reported
// instead of being silently emitted.
func TestEmitRejectsUnsupportedABI(t *testing.T) {
	const src = `
function d $f(d %x) {
@start
	ret %x
}
`
	var buf bytes.Buffer
	target := &RISCV64Target{Out: &buf}
	err := pipeline.CompileSSA([]byte(src), target)
	if err == nil {
		t.Fatalf("expected unsupported floating-point ABI error, got success:\n%s", buf.String())
	}
	if !strings.Contains(err.Error(), "riscv64:") {
		t.Fatalf("unexpected error: %v", err)
	}
}
