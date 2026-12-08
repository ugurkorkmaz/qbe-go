package ir

// HasSideEffects reports whether an instruction must be kept even when its
// result is unused.
//
// Pure arithmetic and loads can be removed by DCE. Stores, calls, parameter
// setup, blits, and vararg helpers cannot. TLS address loads have no
// observable side effect, so DCE may remove them when their result is unused.
func (ins Instruction) HasSideEffects() bool {
	switch ins.Op {
	case Ostoreb, Ostoreh, Ostorew, Ostorel, Ostores, Ostored:
		return true
	case Ocall:
		return true
	case Oarg, Oargc, Oarge, Oargv:
		return true
	case Opar, Oparc, Opare:
		// Keep all parameters in order. The ABI classifier assigns
		// registers by walking the full parameter list, so removing an
		// unused parameter would shift every later parameter.
		return true
	case Oblit, Oblitn:
		return true
	case Ovastart, Ovaarg:
		return true
	case Oalloc4, Oalloc8, Oalloc16:
		// Allocations change stack layout and are kept for simplicity.
		return true
	default:
		return false
	}
}
