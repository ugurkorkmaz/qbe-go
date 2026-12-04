package opt

import (
	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// maxLoweredBlit is the largest constant byte count expanded into explicit
// loads and stores. Larger copies keep the compact inline loop.
const maxLoweredBlit = 32

// LowerBlits replaces small constant-size blits with explicit loads and
// stores when the source and destination provably do not overlap. The resulting
// memory operations can then participate in GVN, store forwarding, dead-store
// elimination, and stack-slot promotion.
func LowerBlits(f *ir.Function) bool {
	hasBlit := false
	for _, b := range f.Blocks {
		for i := range b.Ins {
			if b.Ins[i].Op == ir.Oblit {
				hasBlit = true
				break
			}
		}
		if hasBlit {
			break
		}
	}
	if !hasBlit {
		return false
	}

	analysis.FillUse(f)
	alias := newMemoryAlias(f)
	changed := false

	for _, b := range f.Blocks {
		var out []ir.Instruction
		for i := range b.Ins {
			ins := b.Ins[i]
			if ins.Op != ir.Oblit {
				out = append(out, ins)
				continue
			}

			srcRoot, srcOff, srcOK := alias.locate(ins.Arg[0])
			dstRoot, dstOff, dstOK := alias.locate(ins.Arg[1])
			size, sizeOK := alias.constInt(ins.Arg[2])
			if !srcOK || !dstOK || !sizeOK || size < 0 || size > maxLoweredBlit ||
				!stableAddress(f, ins.Arg[0]) || !stableAddress(f, ins.Arg[1]) {
				out = append(out, ins)
				continue
			}
			if size == 0 {
				changed = true
				continue
			}
			if srcRoot == dstRoot {
				if rangesOverlap(srcOff, int(size), dstOff, int(size)) {
					out = append(out, ins)
					continue
				}
			} else if alias.exactRootsMayAlias(srcRoot, dstRoot) {
				out = append(out, ins)
				continue
			}

			for off := int64(0); off < size; {
				chunk := blitChunk(int(size - off))
				loadOp, storeOp, cls := blitOps(chunk)
				tmp := f.NewTmp("blit", cls)
				out = append(out, ir.Instruction{
					Op:  loadOp,
					Cls: cls,
					To:  tmp,
					Arg: [3]ir.Ref{ins.Arg[0], ir.Undef, ir.Undef},
					Off: int32(off),
				})
				out = append(out, ir.Instruction{
					Op:  storeOp,
					Cls: cls,
					Arg: [3]ir.Ref{tmp, ins.Arg[1], ir.Undef},
					Off: int32(off),
				})
				off += int64(chunk)
			}
			changed = true
		}
		b.Ins = out
	}

	if changed {
		analysis.Liveness(f)
	}
	return changed
}

func blitChunk(size int) int {
	switch {
	case size >= 8:
		return 8
	case size >= 4:
		return 4
	case size >= 2:
		return 2
	default:
		return 1
	}
}

func blitOps(chunk int) (load, store ir.Opcode, cls ir.Class) {
	switch chunk {
	case 8:
		return ir.Oload, ir.Ostorel, ir.Kl
	case 4:
		return ir.Oload, ir.Ostorew, ir.Kw
	case 2:
		return ir.Oloaduh, ir.Ostoreh, ir.Kw
	default:
		return ir.Oloadub, ir.Ostoreb, ir.Kw
	}
}
