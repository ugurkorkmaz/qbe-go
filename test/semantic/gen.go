// Package semantic generates small random but deterministic QBE programs
// with a known expected result. The result is the process exit code of the
// generated $main function.
package semantic

import (
	"fmt"
	"math/rand"
	"strings"
)

// Case is one generated program and the exit code it must produce.
type Case struct {
	Name string
	SSA  []byte
	Want uint8
}

// Generate returns a deterministic set of semantic test cases.
func Generate(seed int64) []Case {
	r := rand.New(rand.NewSource(seed))
	var cases []Case

	for i := 0; i < 8; i++ {
		cases = append(cases, exprCase(r, i))
	}
	for i := 0; i < 6; i++ {
		cases = append(cases, loopCase(r, i))
	}
	for i := 0; i < 6; i++ {
		cases = append(cases, branchCase(r, i))
	}
	for i := 0; i < 4; i++ {
		cases = append(cases, memoryCase(r, i))
	}
	for i := 0; i < 4; i++ {
		cases = append(cases, callCase(r, i))
	}
	for i := 0; i < 2; i++ {
		cases = append(cases, allocLoopCase(r, i))
	}
	for i := 0; i < 2; i++ {
		cases = append(cases, blitCase(r, i))
	}
	for i := 0; i < 2; i++ {
		cases = append(cases, branchPhiCase(r, i))
	}
	for i := 0; i < 2; i++ {
		cases = append(cases, callMemoryCase(r, i))
	}
	return cases
}

type generator struct {
	r    *rand.Rand
	b    strings.Builder
	temp int
}

func newGenerator(r *rand.Rand) *generator {
	return &generator{r: r}
}

func (g *generator) tmp() string {
	t := fmt.Sprintf("%%t%d", g.temp)
	g.temp++
	return t
}

func (g *generator) expr(depth int) (int32, string) {
	if depth <= 0 || g.r.Intn(5) == 0 {
		v := int32(g.r.Intn(256))
		return v, fmt.Sprint(v)
	}

	if g.r.Intn(4) == 0 {
		v, ref := g.expr(depth - 1)
		shift := int32(g.r.Intn(8))
		op := []string{"shl", "shr", "sar"}[g.r.Intn(3)]
		t := g.tmp()
		fmt.Fprintf(&g.b, "\t%s =w %s %s, %d\n", t, op, ref, shift)
		return evalShift(op, v, shift), t
	}

	op := []string{"add", "sub", "mul", "xor", "and", "or"}[g.r.Intn(6)]
	lv, lref := g.expr(depth - 1)
	rv, rref := g.expr(depth - 1)
	t := g.tmp()
	fmt.Fprintf(&g.b, "\t%s =w %s %s, %s\n", t, op, lref, rref)
	return eval(op, lv, rv), t
}

func (g *generator) wrap(body string) []byte {
	return []byte("export function w $main() {\n@start\n" + body + "}\n")
}

func exprCase(r *rand.Rand, index int) Case {
	g := newGenerator(r)
	value, ref := g.expr(4)
	body := g.b.String() + fmt.Sprintf("\tret %s\n", ref)
	return Case{
		Name: fmt.Sprintf("expr/%02d", index),
		SSA:  g.wrap(body),
		Want: uint8(value),
	}
}

func loopCase(r *rand.Rand, index int) Case {
	n := int32(r.Intn(20))
	step := int32(r.Intn(256))
	ssa := fmt.Sprintf(`export function w $main() {
@start
	jmp @loop
@loop
	%%i =w phi @start 0, @body %%i1
	%%s =w phi @start 0, @body %%s1
	%%c =w csltw %%i, %d
	jnz %%c, @body, @done
@body
	%%s1 =w add %%s, %d
	%%i1 =w add %%i, 1
	jmp @loop
@done
	ret %%s
}
`, n, step)
	return Case{
		Name: fmt.Sprintf("loop/%02d", index),
		SSA:  []byte(ssa),
		Want: uint8(n * step),
	}
}

type comparison struct {
	op string
	f  func(a, b int32) bool
}

var comparisons = []comparison{
	{"ceqw", func(a, b int32) bool { return a == b }},
	{"cnew", func(a, b int32) bool { return a != b }},
	{"csltw", func(a, b int32) bool { return a < b }},
	{"cslew", func(a, b int32) bool { return a <= b }},
	{"csgtw", func(a, b int32) bool { return a > b }},
	{"csgew", func(a, b int32) bool { return a >= b }},
	{"cultw", func(a, b int32) bool { return uint32(a) < uint32(b) }},
	{"culew", func(a, b int32) bool { return uint32(a) <= uint32(b) }},
	{"cugtw", func(a, b int32) bool { return uint32(a) > uint32(b) }},
	{"cugew", func(a, b int32) bool { return uint32(a) >= uint32(b) }},
}

func branchCase(r *rand.Rand, index int) Case {
	a := int32(r.Intn(9) - 4)
	b := int32(r.Intn(9) - 4)
	yes := int32(r.Intn(256))
	no := int32(r.Intn(256))
	cmp := comparisons[r.Intn(len(comparisons))]

	want := no
	if cmp.f(a, b) {
		want = yes
	}
	ssa := fmt.Sprintf(`export function w $main() {
@start
	%%c =w %s %d, %d
	jnz %%c, @then, @else
@then
	ret %d
@else
	ret %d
}
`, cmp.op, a, b, yes, no)
	return Case{
		Name: fmt.Sprintf("branch/%02d", index),
		SSA:  []byte(ssa),
		Want: uint8(want),
	}
}

func memoryCase(r *rand.Rand, index int) Case {
	value := int32(r.Intn(256))
	delta := int32(r.Intn(256))
	ssa := fmt.Sprintf(`export function w $main() {
@start
	%%p =l alloc8 16
	%%q =l add %%p, 8
	storew %d, %%q
	%%v =w loadw %%q
	%%r =w add %%v, %d
	ret %%r
}
`, value, delta)
	return Case{
		Name: fmt.Sprintf("memory/%02d", index),
		SSA:  []byte(ssa),
		Want: uint8(value + delta),
	}
}

func callCase(r *rand.Rand, index int) Case {
	argc := []int{1, 2, 3, 5}[index%4]
	args := make([]int32, argc)
	argRefs := make([]string, argc)
	sum := int32(0)
	for i := range args {
		args[i] = int32(r.Intn(256))
		argRefs[i] = fmt.Sprintf("w %d", args[i])
		sum += args[i]
	}
	extra := int32(r.Intn(256))
	sum += extra

	var params, body strings.Builder
	for i := 0; i < argc; i++ {
		if i > 0 {
			params.WriteString(", ")
		}
		fmt.Fprintf(&params, "w %%a%d", i)
	}
	if argc == 1 {
		body.WriteString("\t%s0 =w copy %a0\n")
	} else {
		body.WriteString("\t%s0 =w add %a0, %a1\n")
		for i := 2; i < argc; i++ {
			fmt.Fprintf(&body, "\t%%s%d =w add %%s%d, %%a%d\n", i-1, i-2, i)
		}
	}
	fmt.Fprintf(&body, "\tret %%s%d\n", max(0, argc-2))

	ssa := fmt.Sprintf(`function w $mix(%s) {
@start
%s}
export function w $main() {
@start
	%%r =w call $mix(%s)
	%%out =w add %%r, %d
	ret %%out
}
`, params.String(), body.String(), strings.Join(argRefs, ", "), extra)
	return Case{
		Name: fmt.Sprintf("call/%02d", index),
		SSA:  []byte(ssa),
		Want: uint8(sum),
	}
}

// allocLoopCase keeps a value in a stack allocation across a loop, exercising
// allocation promotion and loop-carried phi insertion.
func allocLoopCase(r *rand.Rand, index int) Case {
	n := int32(r.Intn(12))
	step := int32(r.Intn(256))
	ssa := fmt.Sprintf(`export function w $main() {
@start
	%%p =l alloc4 4
	storew 0, %%p
	jmp @loop
@loop
	%%i =w phi @start 0, @body %%i1
	%%c =w csltw %%i, %d
	jnz %%c, @body, @done
@body
	%%v =w load %%p
	%%v1 =w add %%v, %d
	storew %%v1, %%p
	%%i1 =w add %%i, 1
	jmp @loop
@done
	%%r =w load %%p
	ret %%r
}
`, n, step)
	return Case{
		Name: fmt.Sprintf("allocloop/%02d", index),
		SSA:  []byte(ssa),
		Want: uint8(n * step),
	}
}

// blitCase exercises constant-size blit lowering followed by a load.
func blitCase(r *rand.Rand, index int) Case {
	value := int32(r.Intn(1 << 30))
	ssa := fmt.Sprintf(`export function w $main() {
@start
	%%a =l alloc8 16
	%%b =l alloc8 16
	storew %d, %%a
	blit %%a, %%b, 4
	%%r =w load %%b
	ret %%r
}
`, value)
	return Case{
		Name: fmt.Sprintf("blit/%02d", index),
		SSA:  []byte(ssa),
		Want: uint8(value),
	}
}

// branchPhiCase feeds a phi from two branches, exercising CFG simplification,
// phi elimination, and copy coalescing.
func branchPhiCase(r *rand.Rand, index int) Case {
	a := int32(r.Intn(17) - 8)
	b := int32(r.Intn(17) - 8)
	yes := int32(r.Intn(256))
	no := int32(r.Intn(256))
	want := no
	if a < b {
		want = yes
	}
	ssa := fmt.Sprintf(`export function w $main() {
@start
	%%c =w csltw %d, %d
	jnz %%c, @then, @else
@then
	jmp @merge
@else
	jmp @merge
@merge
	%%x =w phi @then %d, @else %d
	ret %%x
}
`, a, b, yes, no)
	return Case{
		Name: fmt.Sprintf("branchphi/%02d", index),
		SSA:  []byte(ssa),
		Want: uint8(want),
	}
}

// callMemoryCase passes a stack allocation to a helper function, exercising
// pointer arguments, calls, memory forwarding, and caller/callee state.
func callMemoryCase(r *rand.Rand, index int) Case {
	first := int32(r.Intn(128))
	second := int32(r.Intn(128))
	ssa := fmt.Sprintf(`function w $bump(l %%p, w %%d) {
@start
	%%v =w load %%p
	%%n =w add %%v, %%d
	storew %%n, %%p
	ret %%n
}
export function w $main() {
@start
	%%p =l alloc4 4
	storew %d, %%p
	%%a =w call $bump(l %%p, w %d)
	%%b =w call $bump(l %%p, w %d)
	%%r =w load %%p
	%%out =w add %%r, %%b
	ret %%out
}
`, first, second, second)
	return Case{
		Name: fmt.Sprintf("callmemory/%02d", index),
		SSA:  []byte(ssa),
		Want: uint8(first + second + second + (first + second + second)),
	}
}

func eval(op string, a, b int32) int32 {
	switch op {
	case "add":
		return a + b
	case "sub":
		return a - b
	case "mul":
		return a * b
	case "xor":
		return a ^ b
	case "and":
		return a & b
	case "or":
		return a | b
	}
	panic("unknown expression op: " + op)
}

func evalShift(op string, a, b int32) int32 {
	switch op {
	case "shl":
		return int32(uint32(a) << uint(b&31))
	case "shr":
		return int32(uint32(a) >> uint(b&31))
	case "sar":
		return a >> uint(b&31)
	}
	panic("unknown shift op: " + op)
}
