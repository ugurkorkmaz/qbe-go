// Package regalloc contains high-register-pressure programs used to exercise
// spilling and register allocation.
package regalloc

import (
	"fmt"
	"math/rand"
	"strings"
)

// Case is a generated high-pressure program and its expected exit code.
type Case struct {
	Name string
	SSA  []byte
	Want uint8
}

// Generate returns deterministic pressure cases around and above the
// allocator's GPR limit.
func Generate(seed int64) []Case {
	r := rand.New(rand.NewSource(seed))
	sizes := []int{8, 16, 22, 24, 28, 32, 48, 64}
	cases := make([]Case, 0, len(sizes))
	for i, n := range sizes {
		cases = append(cases, pressureCase(r, i, n, i%2 == 1))
	}
	return cases
}

type generator struct {
	b    strings.Builder
	temp int
}

func (g *generator) tmp() string {
	t := fmt.Sprintf("%%t%d", g.temp)
	g.temp++
	return t
}

func pressureCase(r *rand.Rand, index, n int, withCall bool) Case {
	g := &generator{}
	var refs []string
	var want int32
	for i := 0; i < n; i++ {
		a := int32(r.Intn(256))
		b := int32(r.Intn(256))
		refs = append(refs, g.tmp())
		fmt.Fprintf(&g.b, "\t%s =w add %d, %d\n", refs[len(refs)-1], a, b)
		want += a + b
	}

	if withCall {
		g.temp++
		fmt.Fprintf(&g.b, "\t%%ignored%d =w call $touch()\n", g.temp-1)
	}

	acc := refs[0]
	for _, ref := range refs[1:] {
		next := g.tmp()
		fmt.Fprintf(&g.b, "\t%s =w add %s, %s\n", next, acc, ref)
		acc = next
	}

	prefix := ""
	if withCall {
		prefix = "function w $touch() {\n@start\n\tret 0\n}\n"
	}
	ssa := prefix + "export function w $main() {\n@start\n" + g.b.String() +
		fmt.Sprintf("\tret %s\n}\n", acc)
	name := fmt.Sprintf("pressure/%02d-n%d", index, n)
	if withCall {
		name += "-call"
	}
	return Case{Name: name, SSA: []byte(ssa), Want: uint8(want)}
}
