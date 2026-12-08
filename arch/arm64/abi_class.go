package arm64

import "github.com/ugurkorkmaz/qbe-go/ir"

// isfloatv reports whether every leaf field of an aggregate is a float or
// double of the same class. Such a type is a Homogeneous Floating-point
// Aggregate (HFA), for example {s,s,s} or {d,d}.
func (t *ARM64Target) isfloatv(ty *ir.Type, cls *ir.Class, f *ir.Function) bool {
	for _, fld := range ty.Fields {
		if fld.Type == ir.FEnd {
			break
		}
		switch fld.Type {
		case ir.Fs:
			if *cls == ir.Kd {
				return false
			}
			*cls = ir.Ks
		case ir.Fd:
			if *cls == ir.Ks {
				return false
			}
			*cls = ir.Kd
		case ir.FTyp:
			if !t.isfloatv(&f.Types[fld.Len], cls, f) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// arm64Class is the ABI classification of one value.
//
// Examples:
//
//	Kw             -> one GPR, class Kw
//	{s,s,s}        -> HFA, three FPRs, class Ks
//	{w,d}          -> 16-byte non-HFA, two GPRs
//	{b 17}         -> cptr, one GPR holding an address
//	stack argument -> cstk, with stkOff set
//
// reg[] holds assigned register IDs, cls[] holds their value classes, and
// size/align describe the stack or frame blob.
type arm64Class struct {
	class   uint8
	ishfa   bool
	hfaBase ir.Class
	hfaSize uint32
	size    uint64
	align   uint
	nreg    uint8
	ngp     uint8
	nfp     uint8
	reg     [4]int
	cls     [4]ir.Class
	ty      *ir.Type
	stkOff  int
}

const (
	cstk = 1 // pass on the stack
	cptr = 2 // replaced by a pointer
)

func alignUp(v uint64, a uint) uint64 {
	if a <= 1 {
		return v
	}
	return (v + uint64(a) - 1) &^ (uint64(a) - 1)
}

func alignUpInt(v, a int) int {
	if a <= 1 {
		return v
	}
	return (v + a - 1) &^ (a - 1)
}

// classifyAggregate applies the AAPCS64 aggregate rules.
//
// Order matters:
//  1. HFA first. An HFA may be larger than 16 bytes (three doubles).
//  2. Dark/zero-sized or >16-byte non-HFA values are passed by reference.
//  3. Other small values use ceil(size/8) GPRs.
//
// Examples:
//
//	{d,d,d}  -> HFA, 3 FPRs
//	{w,d}    -> 2 GPRs
//	{b 17}   -> one pointer/GPR in cptr mode
func (t *ARM64Target) classifyAggregate(ty *ir.Type, f *ir.Function) arm64Class {
	c := arm64Class{ty: ty, align: 8}
	if ty.Align > 8 {
		c.align = ty.Align
	}
	sz := (ty.Size + 7) &^ 7
	c.size = sz
	c.hfaBase = ir.Kx
	hfa := !ty.IsDark && t.isfloatv(ty, &c.hfaBase, f)
	baseSize := uint64(4)
	if c.hfaBase == ir.Kd {
		baseSize = 8
	}
	if hfa {
		count := ty.Size / baseSize
		if count == 0 || count > 4 {
			hfa = false
		} else {
			c.ishfa = true
			c.hfaSize = uint32(count)
			c.nfp = uint8(count)
			c.nreg = uint8(count)
			for n := uint32(0); n < c.hfaSize; n++ {
				c.cls[n] = c.hfaBase
			}
			return c
		}
	}

	if ty.IsDark || sz > 16 || sz == 0 {
		c.class = cptr
		c.size = 8
		c.ngp = 1
		c.nreg = 1
		c.cls[0] = ir.Kl
		c.align = 8
		return c
	}

	c.ngp = uint8(sz / 8)
	c.nreg = c.ngp
	for n := range c.cls {
		c.cls[n] = ir.Kl
	}
	return c
}

// classifyReturn assigns return locations.
// HFA/non-HFA small values use v0.../x0...; large values use the sret
// register x8 and return no value registers.
func (t *ARM64Target) classifyReturn(ty *ir.Type, f *ir.Function) arm64Class {
	c := t.classifyAggregate(ty, f)
	if c.class&cptr != 0 {
		c.ngp = 0
		c.nreg = 0
		return c
	}
	if c.ishfa {
		for n := uint8(0); n < c.nreg; n++ {
			c.reg[n] = paramFPR[n]
			c.cls[n] = c.hfaBase
		}
	} else {
		for n := uint8(0); n < c.nreg; n++ {
			c.reg[n] = paramGPR[n]
			c.cls[n] = ir.Kl
		}
	}
	return c
}

// classifyIns assigns one argument or parameter.
//
// gp/fp are the remaining GPR/FPR lists. stk is the next free stack offset.
// The function returns the updated lists and offset so the caller can process
// arguments in source order.
//
// Apple detail: a scalar word/float uses a 4-byte stack slot, while long,
// double, and aggregate values use 8-byte slots. This matches clang.
func (t *ARM64Target) classifyIns(ins *ir.Instruction, gp, fp []int, stk int, f *ir.Function) (arm64Class, []int, []int, int) {
	c := arm64Class{align: 8, size: 8}

	if ins.Op == ir.Opar || ins.Op == ir.Oarg {
		c.nreg = 1
		c.cls[0] = ins.Cls
		c.size = 8
		if t.Apple && !ins.Cls.IsWide() {
			c.size = 4
		}
		c.align = uint(c.size)
		if ins.Cls.IsFloat() {
			if len(fp) > 0 {
				c.reg[0] = fp[0]
				c.nfp = 1
				fp = fp[1:]
			} else {
				c.class |= cstk
				c.stkOff = alignUpInt(stk, int(c.align))
				stk = c.stkOff + int(c.size)
			}
		} else {
			if len(gp) > 0 {
				c.reg[0] = gp[0]
				c.ngp = 1
				gp = gp[1:]
			} else {
				c.class |= cstk
				c.stkOff = alignUpInt(stk, int(c.align))
				stk = c.stkOff + int(c.size)
			}
		}
		return c, gp, fp, stk
	}

	ty := &f.Types[ins.Arg[0].Val]
	c = t.classifyAggregate(ty, f)
	if c.class&cptr != 0 {
		c.size = 8
		if len(gp) > 0 {
			c.reg[0] = gp[0]
			c.ngp = 1
			c.nreg = 1
			gp = gp[1:]
		} else {
			c.class |= cstk
			c.stkOff = alignUpInt(stk, 8)
			stk = c.stkOff + 8
		}
		return c, gp, fp, stk
	}

	if c.ishfa {
		if len(fp) >= int(c.nfp) {
			for n := uint8(0); n < c.nfp; n++ {
				c.reg[n] = fp[n]
			}
			fp = fp[c.nfp:]
		} else {
			c.class |= cstk
			c.stkOff = alignUpInt(stk, int(c.align))
			stk = c.stkOff + int(c.size)
			fp = nil
		}
		return c, gp, fp, stk
	}

	if len(gp) >= int(c.ngp) {
		for n := uint8(0); n < c.ngp; n++ {
			c.reg[n] = gp[n]
		}
		gp = gp[c.ngp:]
	} else {
		c.class |= cstk
		c.stkOff = alignUpInt(stk, int(c.align))
		stk = c.stkOff + int(c.size)
		gp = nil
	}
	return c, gp, fp, stk
}

// chunkOffset is the byte offset of the n-th register-sized piece.
// HFA doubles are 8 bytes apart, HFA floats 4 bytes apart, and non-HFA
// pieces are 8-byte eightbytes.
func chunkOffset(c *arm64Class, n uint8) uint64 {
	if c.ishfa {
		if c.hfaBase == ir.Kd {
			return uint64(n) * 8
		}
		return uint64(n) * 4
	}
	return uint64(n) * 8
}

// storeOpForClass returns the store instruction matching a value class.
func storeOpForClass(cls ir.Class) ir.Opcode {
	switch cls {
	case ir.Kw:
		return ir.Ostorew
	case ir.Ks:
		return ir.Ostores
	case ir.Kd:
		return ir.Ostored
	default:
		return ir.Ostorel
	}
}
