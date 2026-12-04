//go:build darwin && arm64

package abi_test

import (
	"os"
	"testing"

	"github.com/ugurkorkmaz/qbe-go/test/harness"
)

type testCase struct {
	name string
	ssa  string
	want uint8
}

var cases = []testCase{
	{
		name: "ten-int-args",
		want: 55,
		ssa: `function w $sum10(w %a0, w %a1, w %a2, w %a3, w %a4,
                          w %a5, w %a6, w %a7, w %a8, w %a9) {
@start
	%s0 =w add %a0, %a1
	%s1 =w add %s0, %a2
	%s2 =w add %s1, %a3
	%s3 =w add %s2, %a4
	%s4 =w add %s3, %a5
	%s5 =w add %s4, %a6
	%s6 =w add %s5, %a7
	%s7 =w add %s6, %a8
	%s8 =w add %s7, %a9
	ret %s8
}
export function w $main() {
@start
	%r =w call $sum10(w 1, w 2, w 3, w 4, w 5, w 6, w 7, w 8, w 9, w 10)
	ret %r
}
`,
	},
	{
		name: "mixed-int-float",
		want: 10,
		ssa: `function d $mix(d %a, w %b, d %c, w %d) {
@start
	%x =d add %a, %c
	%i =w add %b, %d
	%f =d swtof %i
	%r =d add %x, %f
	ret %r
}
export function w $main() {
@start
	%r =d call $mix(d d_1.5, w 3, d d_2.5, w 3)
	%i =w dtosi %r
	ret %i
}
`,
	},
	{
		name: "mixed-int-float-8",
		want: 46,
		ssa: `function d $mix(w %a0, w %a1, w %a2, w %a3,
                           w %a4, w %a5, w %a6, w %a7,
                           d %d0, d %d1, d %d2, d %d3) {
@start
	%s0 =w add %a0, %a1
	%s1 =w add %s0, %a2
	%s2 =w add %s1, %a3
	%s3 =w add %s2, %a4
	%s4 =w add %s3, %a5
	%s5 =w add %s4, %a6
	%s6 =w add %s5, %a7
	%f0 =d swtof %s6
	%f1 =d add %f0, %d0
	%f2 =d add %f1, %d1
	%f3 =d add %f2, %d2
	%f4 =d add %f3, %d3
	ret %f4
}
export function w $main() {
@start
	%r =d call $mix(w 1, w 2, w 3, w 4, w 5, w 6, w 7, w 8,
	                d d_1.0, d d_2.0, d d_3.0, d d_4.0)
	%i =w dtosi %r
	ret %i
}
`,
	},
	{
		name: "mixed-stack",
		want: 110,
		ssa: `function d $mix(w %a0, w %a1, w %a2, w %a3, w %a4,
                           w %a5, w %a6, w %a7, w %a8, w %a9,
                           d %d0, d %d1, d %d2, d %d3, d %d4,
                           d %d5, d %d6, d %d7, d %d8, d %d9) {
@start
	%s0 =w add %a0, %a1
	%s1 =w add %s0, %a2
	%s2 =w add %s1, %a3
	%s3 =w add %s2, %a4
	%s4 =w add %s3, %a5
	%s5 =w add %s4, %a6
	%s6 =w add %s5, %a7
	%s7 =w add %s6, %a8
	%s8 =w add %s7, %a9
	%f0 =d swtof %s8
	%f1 =d add %f0, %d0
	%f2 =d add %f1, %d1
	%f3 =d add %f2, %d2
	%f4 =d add %f3, %d3
	%f5 =d add %f4, %d4
	%f6 =d add %f5, %d5
	%f7 =d add %f6, %d6
	%f8 =d add %f7, %d7
	%f9 =d add %f8, %d8
	%f10 =d add %f9, %d9
	ret %f10
}
export function w $main() {
@start
	%r =d call $mix(w 1, w 2, w 3, w 4, w 5, w 6, w 7, w 8, w 9, w 10,
	                d d_1.0, d d_2.0, d d_3.0, d d_4.0, d d_5.0,
	                d d_6.0, d d_7.0, d d_8.0, d d_9.0, d d_10.0)
	%i =w dtosi %r
	ret %i
}
`,
	},
}

func TestABICompile(t *testing.T) {
	harness.RequireCC(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			asm := harness.CompileSSA(t, []byte(tc.ssa))
			harness.Assemble(t, asm)
		})
	}
}

func TestABIRuntime(t *testing.T) {
	if os.Getenv("QBE_RUNTIME") != "1" {
		t.Skip("set QBE_RUNTIME=1 to execute generated binaries")
	}
	harness.RequireCC(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			asm := harness.CompileSSA(t, []byte(tc.ssa))
			_, got := harness.Run(t, asm, "")
			if got != int(tc.want) {
				t.Fatalf("exit code mismatch: want %d, got %d\n%s", tc.want, got, tc.ssa)
			}
		})
	}
}
