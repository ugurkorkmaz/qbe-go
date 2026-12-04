package bf

import (
	"strings"
	"testing"
)

func TestParseNormalizesRunsAndComments(t *testing.T) {
	ops, err := Parse([]byte("comment ++--+ ><<. , [ - ]"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Op{
		{Kind: Add, Arg: 1},
		{Kind: Move, Arg: -1},
		{Kind: Output},
		{Kind: Input},
		{Kind: Clear},
	}
	if len(ops) != len(want) {
		t.Fatalf("expected %d ops, got %d: %+v", len(want), len(ops), ops)
	}
	for i := range want {
		if ops[i].Kind != want[i].Kind || ops[i].Arg != want[i].Arg {
			t.Fatalf("op %d: expected %+v, got %+v", i, want[i], ops[i])
		}
	}
}

func TestParseKeepsEmptyLoops(t *testing.T) {
	ops, err := Parse([]byte("[][[]]"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 2 || ops[0].Kind != Loop || len(ops[0].Body) != 0 {
		t.Fatalf("expected an empty loop followed by a nested loop, got %+v", ops)
	}
	outer := ops[1]
	if outer.Kind != Loop || len(outer.Body) != 1 {
		t.Fatalf("expected a nested loop, got %+v", outer)
	}
	if outer.Body[0].Kind != Loop || len(outer.Body[0].Body) != 0 {
		t.Fatalf("expected the inner loop to remain empty, got %+v", outer.Body[0])
	}
}

func TestParseRejectsUnmatchedBrackets(t *testing.T) {
	for _, src := range []string{"[", "]", "[[]"} {
		if _, err := Parse([]byte(src)); err == nil {
			t.Fatalf("expected an error for %q", src)
		}
	}
}

func TestCompileProducesQBE(t *testing.T) {
	ssa, err := Compile([]byte("++++++++++[>+++++++<-]>."))
	if err != nil {
		t.Fatal(err)
	}
	text := string(ssa)
	for _, want := range []string{
		"export function w $main() {",
		"=l alloc8 30000",
		"call $memset",
		"=l phi",
		"=w loadub",
		"call $putchar(w",
		"ret 0",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("generated SSA does not contain %q:\n%s", want, text)
		}
	}
}

func TestCompileUsesConfiguredTapeSize(t *testing.T) {
	ssa, err := CompileWithOptions([]byte("+"), Options{TapeSize: 64})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(ssa), "=l alloc8 64") {
		t.Fatalf("generated SSA does not use the configured tape size:\n%s", ssa)
	}
}
