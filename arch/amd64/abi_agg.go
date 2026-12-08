package amd64

import "github.com/ugurkorkmaz/qbe-go/ir"

// amd64Agg is the System V classification of one aggregate value.
//
// Each eightbyte of an aggregate up to 16 bytes is either INTEGER (Kl) or SSE
// (Kd). Larger, empty, dark, or over-aligned aggregates are passed in memory.
type amd64Agg struct {
	inmem bool
	size  uint64 // ABI-rounded size
	align uint
	cls   [2]ir.Class
}

func (c amd64Agg) chunks() int {
	if c.inmem {
		return 0
	}
	n := int((c.size + 7) / 8)
	if n > 2 {
		n = 2
	}
	return n
}

func (c amd64Agg) counts() (int, int) {
	ni, ns := 0, 0
	for n := 0; n < c.chunks(); n++ {
		if chunkClass(c, n).IsFloat() {
			ns++
		} else {
			ni++
		}
	}
	return ni, ns
}

func chunkClass(c amd64Agg, n int) ir.Class {
	if c.cls[n] == ir.Kx {
		return ir.Kl
	}
	return c.cls[n]
}

func alignUpInt(v, a int) int {
	if a < 1 {
		a = 1
	}
	return (v + a - 1) &^ (a - 1)
}

// allocFrame reserves bytes at the bottom of the fixed frame and returns the
// distance from rbp to the start of the block.
func (t *AMD64Target) allocFrame(f *ir.Function, size, align int) int {
	if align < 1 {
		align = 1
	}
	if align > 16 {
		align = 16
	}
	base := alignUpInt(f.FrameSize, align)
	f.FrameSize = base + size
	return f.FrameSize
}

func (t *AMD64Target) classifyAggregate(ty *ir.Type, f *ir.Function) amd64Agg {
	c := amd64Agg{align: ty.Align}
	if c.align < 8 {
		c.align = 8
	}
	if c.align > 16 {
		c.inmem = true
		c.align = 8
	}
	c.size = (ty.Size + uint64(c.align) - 1) &^ (uint64(c.align) - 1)
	if ty.IsDark || ty.Size == 0 || c.size > 16 {
		c.inmem = true
		return c
	}
	c.cls[0], c.cls[1] = ir.Kx, ir.Kx
	t.classifyFields(&c, ty, f, 0)
	for n := 0; n < c.chunks(); n++ {
		if c.cls[n] == ir.Kx {
			c.cls[n] = ir.Kl
		}
	}
	return c
}

func (t *AMD64Target) classifyFields(c *amd64Agg, ty *ir.Type, f *ir.Function, base uint64) {
	for _, fld := range ty.Fields {
		if fld.Type == ir.FEnd {
			break
		}
		off := base + fld.Offset
		count := fld.Count
		if count == 0 {
			count = 1
		}
		switch fld.Type {
		case ir.FPad:
			continue
		case ir.Fb, ir.Fh, ir.Fw, ir.Fl, ir.Fs, ir.Fd:
			elem, float := uint64(1), false
			switch fld.Type {
			case ir.Fb:
				elem = 1
			case ir.Fh:
				elem = 2
			case ir.Fw:
				elem = 4
			case ir.Fl:
				elem = 8
			case ir.Fs:
				elem, float = 4, true
			case ir.Fd:
				elem, float = 8, true
			}
			for n := uint64(0); n < count; n++ {
				markAggBytes(c, off+n*elem, elem, float)
			}
		case ir.FTyp:
			if int(fld.Len) >= len(f.Types) {
				c.inmem = true
				continue
			}
			nested := &f.Types[fld.Len]
			if nested.IsDark {
				c.inmem = true
				continue
			}
			for n := uint64(0); n < count; n++ {
				t.classifyFields(c, nested, f, off+n*nested.Size)
			}
		}
	}
}

func markAggBytes(c *amd64Agg, off, size uint64, float bool) {
	for n := uint64(0); n < size; n++ {
		idx := int((off + n) / 8)
		if idx < 0 || idx > 1 {
			continue
		}
		if float {
			if c.cls[idx] == ir.Kx {
				c.cls[idx] = ir.Kd
			}
		} else {
			c.cls[idx] = ir.Kl
		}
	}
}
