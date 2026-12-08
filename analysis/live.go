package analysis

import (
	"github.com/ugurkorkmaz/qbe-go/ir"
	"github.com/ugurkorkmaz/qbe-go/util"
)

// Liveness computes block In/Out/Gen/Kill sets in a fixed-point loop.
//
// The equations are:
//
//	LiveOut(B) = union of LiveIn(S) for successors S, adjusted for phis
//	LiveIn(B)  = Gen(B) U (LiveOut(B) - Kill(B))
//
// Gen contains temporaries used before being defined in the block. Kill
// contains temporaries defined by the block. Phi nodes are handled on the
// edge: only the argument belonging to the predecessor edge is live.
func Liveness(f *ir.Function) {
	// 1. Initialize bitsets, reusing prior storage when the size still fits.
	for _, b := range f.Blocks {
		b.In = resetSet(b.In, f.NTmp)
		b.Out = resetSet(b.Out, f.NTmp)
		b.Gen = resetSet(b.Gen, f.NTmp)
		b.Kill = resetSet(b.Kill, f.NTmp)

		for _, ins := range b.Ins {
			for _, arg := range ins.Arg {
				if arg.IsTmp() && !b.Kill.Has(arg.Val) {
					b.Gen.Set(arg.Val)
				}
			}
			if ins.To.IsTmp() {
				b.Kill.Set(ins.To.Val)
			}
		}

		if b.Jmp.Arg.IsTmp() && !b.Kill.Has(b.Jmp.Arg.Val) {
			b.Gen.Set(b.Jmp.Arg.Val)
		}
	}

	// 2. Iteratively solve dataflow equations. Scratch sets avoid allocating
	// two bitsets per block and iteration.
	newOut := util.NewBitSet(f.NTmp)
	newIn := util.NewBitSet(f.NTmp)
	changed := true
	for changed {
		changed = false
		for i := len(f.Blocks) - 1; i >= 0; i-- {
			b := f.Blocks[i]

			newOut.Reset()
			if b.S1 != nil {
				liveOn(newOut, b, b.S1)
			}
			if b.S2 != nil {
				liveOn(newOut, b, b.S2)
			}

			if b.Out.Union(newOut) {
				changed = true
			}

			newIn.Reset()
			newIn.Copy(b.Out)
			newIn.Diff(b.Kill)
			newIn.Union(b.Gen)

			if b.In.Union(newIn) {
				changed = true
			}
		}
	}
}

// resetSet reuses an existing bitset's storage when it already has the right
// size, clearing it for a fresh liveness pass.
func resetSet(b util.BitSet, size uint32) util.BitSet {
	nwords := int((size + 63) / 64)
	if cap(b.Words) < nwords {
		b.Words = make([]uint64, nwords)
	} else {
		b.Words = b.Words[:nwords]
	}
	clear(b.Words)
	b.Size = size
	return b
}

// liveOn adds the values live on the specific edge b -> s. A phi's
// destination is not live just because the successor is reachable; only the
// argument supplied by this predecessor is live on this edge.
func liveOn(v util.BitSet, b *ir.Block, s *ir.Block) {
	v.Union(s.In)

	for _, p := range s.Phis {
		if p.To.IsTmp() {
			v.Clear(p.To.Val)
		}
	}

	for _, p := range s.Phis {
		for i, arg := range p.Args {
			if p.Blks[i] == b && arg.IsTmp() {
				v.Set(arg.Val)
			}
		}
	}
}
