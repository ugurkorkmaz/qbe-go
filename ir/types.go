package ir

// Class is the width/type class of a value.
//
// The backend uses it to pick registers and instructions:
//
//	Kw = 32-bit integer
//	Kl = 64-bit integer
//	Ks = 32-bit float
//	Kd = 64-bit double
//	Kb/Kh = byte/halfword (used by a few narrow operations)
//	Kx = no class / unknown
type Class int8

const (
	Kx Class = -1 // no class
	Kw Class = 0  // 32-bit integer
	Kl Class = 1  // 64-bit integer
	Ks Class = 2  // 32-bit float
	Kd Class = 3  // 64-bit double
	Kb Class = 4  // byte
	Kh Class = 5  // halfword
)

// String returns the one-letter QBE spelling of the class.
func (c Class) String() string {
	switch c {
	case Kw:
		return "w"
	case Kl:
		return "l"
	case Ks:
		return "s"
	case Kd:
		return "d"
	case Kb:
		return "b"
	case Kh:
		return "h"
	default:
		return "x"
	}
}

// IsWide reports whether the class occupies a 64-bit value slot.
func (c Class) IsWide() bool {
	return uint(c)&1 != 0
}

// IsFloat reports whether the class lives in a floating-point register.
func (c Class) IsFloat() bool {
	return c == Ks || c == Kd
}
