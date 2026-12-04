package opt

import (
	"math"

	"github.com/ugurkorkmaz/qbe-go/ir"
)

// Fold evaluates a constant operation. It returns ok=false when the
// operation cannot be folded safely (division by zero, unsupported opcode,
// or an operand that is not a valid constant).
//
// The class decides whether the operands are integers, floats, or doubles.
func Fold(f *ir.Function, op ir.Opcode, cls ir.Class, cl, cr ir.Constant) (ir.Constant, bool) {
	if cls == ir.Kw || cls == ir.Kl {
		return foldInt(op, cls == ir.Kl, cl, cr)
	}
	return foldFlt(op, cls == ir.Kd, cl, cr)
}

func foldInt(op ir.Opcode, wide bool, cl, cr ir.Constant) (ir.Constant, bool) {
	if wide {
		return foldInt64(op, int64(cl.Val), int64(cr.Val))
	}
	return foldInt32(op, int32(uint32(cl.Val)), int32(uint32(cr.Val)))
}

func foldInt32(op ir.Opcode, l, r int32) (ir.Constant, bool) {
	var res uint32
	switch op {
	case ir.Oadd:
		res = uint32(l) + uint32(r)
	case ir.Osub:
		res = uint32(l) - uint32(r)
	case ir.Oneg:
		res = -uint32(l)
	case ir.Omul:
		res = uint32(l) * uint32(r)
	case ir.Odiv, ir.Orem, ir.Oudiv, ir.Ourem:
		if r == 0 {
			return ir.Constant{}, false
		}
		if op == ir.Odiv || op == ir.Orem {
			if l == -1<<31 && r == -1 {
				return ir.Constant{}, false
			}
			if op == ir.Odiv {
				res = uint32(l / r)
			} else {
				res = uint32(l % r)
			}
		} else if op == ir.Oudiv {
			res = uint32(l) / uint32(r)
		} else {
			res = uint32(l) % uint32(r)
		}
	case ir.Oand:
		res = uint32(l) & uint32(r)
	case ir.Oor:
		res = uint32(l) | uint32(r)
	case ir.Oxor:
		res = uint32(l) ^ uint32(r)
	case ir.Oshl:
		res = uint32(l) << (uint32(r) & 31)
	case ir.Oshr:
		res = uint32(l) >> (uint32(r) & 31)
	case ir.Osar:
		res = uint32(l >> (uint32(r) & 31))
	case ir.Oceqw:
		res = boolWord(l == r)
	case ir.Ocnew:
		res = boolWord(l != r)
	case ir.Ocsltw:
		res = boolWord(l < r)
	case ir.Ocslew:
		res = boolWord(l <= r)
	case ir.Ocsgtw:
		res = boolWord(l > r)
	case ir.Ocsgew:
		res = boolWord(l >= r)
	case ir.Ocultw:
		res = boolWord(uint32(l) < uint32(r))
	case ir.Oculew:
		res = boolWord(uint32(l) <= uint32(r))
	case ir.Ocugtw:
		res = boolWord(uint32(l) > uint32(r))
	case ir.Ocugew:
		res = boolWord(uint32(l) >= uint32(r))
	default:
		return ir.Constant{}, false
	}
	return ir.Constant{Val: uint64(res)}, true
}

func foldInt64(op ir.Opcode, l, r int64) (ir.Constant, bool) {
	var res uint64
	switch op {
	case ir.Oadd:
		res = uint64(l) + uint64(r)
	case ir.Osub:
		res = uint64(l) - uint64(r)
	case ir.Oneg:
		res = -uint64(l)
	case ir.Omul:
		res = uint64(l) * uint64(r)
	case ir.Odiv, ir.Orem, ir.Oudiv, ir.Ourem:
		if r == 0 {
			return ir.Constant{}, false
		}
		if op == ir.Odiv || op == ir.Orem {
			if l == -1<<63 && r == -1 {
				return ir.Constant{}, false
			}
			if op == ir.Odiv {
				res = uint64(l / r)
			} else {
				res = uint64(l % r)
			}
		} else if op == ir.Oudiv {
			res = uint64(l) / uint64(r)
		} else {
			res = uint64(l) % uint64(r)
		}
	case ir.Oand:
		res = uint64(l) & uint64(r)
	case ir.Oor:
		res = uint64(l) | uint64(r)
	case ir.Oxor:
		res = uint64(l) ^ uint64(r)
	case ir.Oshl:
		res = uint64(l) << (uint64(r) & 63)
	case ir.Oshr:
		res = uint64(l) >> (uint64(r) & 63)
	case ir.Osar:
		res = uint64(l >> (uint64(r) & 63))
	case ir.Oceql:
		res = uint64(boolWord(l == r))
	case ir.Ocnel:
		res = uint64(boolWord(l != r))
	case ir.Ocsltl:
		res = uint64(boolWord(l < r))
	case ir.Ocslel:
		res = uint64(boolWord(l <= r))
	case ir.Ocsgtl:
		res = uint64(boolWord(l > r))
	case ir.Ocsgel:
		res = uint64(boolWord(l >= r))
	case ir.Ocultl:
		res = uint64(boolWord(uint64(l) < uint64(r)))
	case ir.Oculel:
		res = uint64(boolWord(uint64(l) <= uint64(r)))
	case ir.Ocugtl:
		res = uint64(boolWord(uint64(l) > uint64(r)))
	case ir.Ocugel:
		res = uint64(boolWord(uint64(l) >= uint64(r)))
	default:
		return ir.Constant{}, false
	}
	return ir.Constant{Val: res}, true
}

func boolWord(v bool) uint32 {
	if v {
		return 1
	}
	return 0
}

func foldFlt(op ir.Opcode, wide bool, cl, cr ir.Constant) (ir.Constant, bool) {
	if !wide {
		l := math.Float32frombits(uint32(cl.Val))
		r := math.Float32frombits(uint32(cr.Val))
		var res float32
		switch op {
		case ir.Oadd:
			res = l + r
		case ir.Osub:
			res = l - r
		case ir.Omul:
			res = l * r
		case ir.Odiv:
			if r == 0 {
				return ir.Constant{}, false
			}
			res = l / r
		default:
			return ir.Constant{}, false
		}
		return ir.Constant{Val: uint64(math.Float32bits(res))}, true
	} else {
		l := math.Float64frombits(cl.Val)
		r := math.Float64frombits(cr.Val)
		var res float64
		switch op {
		case ir.Oadd:
			res = l + r
		case ir.Osub:
			res = l - r
		case ir.Omul:
			res = l * r
		case ir.Odiv:
			if r == 0 {
				return ir.Constant{}, false
			}
			res = l / r
		default:
			return ir.Constant{}, false
		}
		return ir.Constant{Val: math.Float64bits(res)}, true
	}
}
