// Package ir defines the QBE intermediate representation.
//
// The IR is intentionally small. A function is a list of basic blocks. A
// block has phi nodes, straight-line instructions, and one terminator jump.
// Values are referenced with Ref; a Ref can point to a temporary, a constant,
// a physical register, a symbol, a stack slot, or a frame location.
//
// Example:
//
//	%sum =w add %a, %b
//	ret %sum
//
// The instruction above has Op=Oadd, Cls=Kw, To=%sum, and Arg={%a, %b}.
// Instructions always carry up to three argument slots; unused slots contain
// Undef.
package ir
