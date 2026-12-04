package ir

import "fmt"

// Opcode identifies an IR operation.
//
// Argument convention:
//
//	Instruction.To      = destination (Undef when there is no result)
//	Instruction.Arg[0]  = first operand
//	Instruction.Arg[1]  = second operand
//	Instruction.Arg[2]  = third operand
//
// For example, "%c =w add %a, %b" is:
//
//	Op=Oadd, Cls=Kw, To=%c, Arg={%a, %b, undef}
//
// Opcodes after Onop are internal lowering helpers. They are not written by
// users in .ssa files.
const (
	Oxxx Opcode = iota

	// Arithmetic and bits. The instruction class (Cls) decides whether the
	// operation is 32-bit, 64-bit, float, or double.
	Oadd
	Osub
	Oneg
	Odiv
	Orem
	Oudiv
	Ourem
	Omul
	Oand
	Oor
	Oxor
	Osar
	Oshr
	Oshl

	// Comparisons
	Oceqw
	Ocnew
	Ocsgew
	Ocsgtw
	Ocslew
	Ocsltw
	Ocugew
	Ocugtw
	Oculew
	Ocultw

	Oceql
	Ocnel
	Ocsgel
	Ocsgtl
	Ocslel
	Ocsltl
	Ocugel
	Ocugtl
	Oculel
	Ocultl

	Oceqs
	Ocges
	Ocgts
	Ocles
	Oclts
	Ocnes
	Ocos
	Ocuos

	Oceqd
	Ocged
	Ocgtd
	Ocled
	Ocltd
	Ocned
	Ocod
	Ocuod

	// Memory. Store instructions have no result and use Arg[0]=value and
	// Arg[1]=address. Loads put the result in To and use Arg[0]=address.
	Ostoreb
	Ostoreh
	Ostorew
	Ostorel
	Ostores
	Ostored

	Oloadsb
	Oloadub
	Oloadsh
	Oloaduh
	Oloadsw
	Oloaduw
	Oload

	// Extensions, truncations, and conversions.
	// Example: "%x =w extsb %b" sign-extends the low byte of %b.
	Oextsb
	Oextub
	Oextsh
	Oextuh
	Oextsw
	Oextuw

	Oexts
	Otruncd
	Ostosi
	Ostoui
	Odtosi
	Odtoui
	Oswtof
	Ouwtof
	Osltof
	Oultof
	Ocast

	// Static stack allocation. Arg[0] is the requested byte size. The
	// backend may place the allocation in the fixed frame or adjust SP for a
	// dynamic size.
	Oalloc4
	Oalloc8
	Oalloc16

	// Variadic Function Helpers
	Ovaarg
	Ovastart

	// Copy is a simple assignment. It is also used by phi elimination and
	// ABI lowering to move values between locations.
	Ocopy
	Onop // Internal opcodes start here.

	// Internal operations created by the parser/ABI/lowering passes.
	Oaddr
	Ocall
	Opar     // scalar function parameter
	Oparc    // aggregate function parameter; Arg[0] is a type reference
	Opare    // environment parameter, passed in x9 on ARM64
	Oarg     // scalar call argument
	Oargc    // aggregate call argument; Arg[0]=type, Arg[1]=pointer
	Oarge    // environment call argument, passed in x9
	Oargv    // marker that the following arguments are variadic
	Oretc    // aggregate return (not currently emitted directly)
	Omadd    // dst = src1 * src2 + src3
	Omsub    // dst = src3 - src1 * src2
	Oblit    // memmove(dst=Arg[1], src=Arg[0], n=Arg[2])
	Otlsaddr // load the thread-local address of Arg[0]
)

// opNames is only for diagnostics and comments in generated assembly.
// A missing entry prints "opN" and does not affect code generation.
var opNames = map[Opcode]string{
	Oadd: "add", Osub: "sub", Oneg: "neg", Odiv: "div", Orem: "rem",
	Oudiv: "udiv", Ourem: "urem", Omul: "mul", Oand: "and", Oor: "or",
	Oxor: "xor", Osar: "sar", Oshr: "shr", Oshl: "shl",
	Oceqw: "ceqw", Ocnew: "cnew", Ocsgew: "csgew", Ocsgtw: "csgtw",
	Ocslew: "cslew", Ocsltw: "csltw", Ocugew: "cugew", Ocugtw: "cugtw",
	Oculew: "culew", Ocultw: "cultw",
	Oceql: "ceql", Ocnel: "cnel", Ocsgel: "csgel", Ocsgtl: "csgtl",
	Ocslel: "cslel", Ocsltl: "csltl", Ocugel: "cugel", Ocugtl: "cugtl",
	Oculel: "culel", Ocultl: "cultl",
	Oceqs: "ceqs", Ocges: "cges", Ocgts: "cgts", Ocles: "cles",
	Oclts: "clts", Ocnes: "cnes", Ocos: "cos", Ocuos: "cuos",
	Oceqd: "ceqd", Ocged: "cged", Ocgtd: "cgtd", Ocled: "cled",
	Ocltd: "cltd", Ocned: "cned", Ocod: "cod", Ocuod: "cuod",
	Ostoreb: "storeb", Ostoreh: "storeh", Ostorew: "storew", Ostorel: "storel",
	Ostores: "stores", Ostored: "stored",
	Oloadsb: "loadsb", Oloadub: "loadub", Oloadsh: "loadsh", Oloaduh: "loaduh",
	Oloadsw: "loadsw", Oloaduw: "loaduw", Oload: "load",
	Oextsb: "extsb", Oextub: "extub", Oextsh: "extsh", Oextuh: "extuh",
	Oextsw: "extsw", Oextuw: "extuw", Oexts: "exts", Otruncd: "truncd",
	Ostosi: "stosi", Ostoui: "stoui", Odtosi: "dtosi", Odtoui: "dtoui",
	Oswtof: "swtof", Ouwtof: "uwtof", Osltof: "sltof", Oultof: "ultof",
	Ocast:   "cast",
	Oalloc4: "alloc4", Oalloc8: "alloc8", Oalloc16: "alloc16",
	Ovaarg: "vaarg", Ovastart: "vastart",
	Ocopy: "copy", Onop: "nop", Ocall: "call",
	Oaddr: "addr", Opar: "par", Oparc: "parc", Opare: "pare",
	Oarg: "arg", Oargc: "argc", Oarge: "arge", Oargv: "argv",
	Oretc: "retc", Omadd: "madd", Omsub: "msub", Oblit: "blit",
	Otlsaddr: "tlsaddr",
}

func (o Opcode) String() string {
	if name, ok := opNames[o]; ok {
		return name
	}
	return fmt.Sprintf("op%d", o)
}
