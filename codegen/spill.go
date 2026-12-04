package codegen

import (
	"sort"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/arch"
	"github.com/ugurkorkmaz/qbe-go/ir"
	"github.com/ugurkorkmaz/qbe-go/util"
)

// Spill inserts stack traffic so register pressure stays inside the target's
// limits.
//
// The pass has four stages:
//
//  1. Mark values live across calls. They must not stay in caller-saved
//     registers, so they are spilled unconditionally.
//  2. Scan blocks backwards and spill the cheapest values whenever too many
//     are live at once.
//  3. Give every spilled value a unique frame slot.
//  4. Rewrite definitions/uses into store/load pairs (rewriteSpills), then
//     place constant-size alloc blocks in the same frame (lowerAllocs).
//
// Example of a rewritten value:
//
//	%x = add %a, %b      // %x is spilled
//	use %x
//
// becomes:
//
//	%t = add %a, %b
//	store %t, slot(%x)
//	%u = load slot(%x)
//	use %u
func Spill(f *ir.Function, target arch.Target) {
	// Reset slot assignments so repeated spill passes stay consistent.
	for i := range f.Temps {
		f.Temps[i].Slot = -1
	}

	// FillLoop weights hot blocks; FillCost turns those weights into a spill
	// priority. Without this, all costs are zero and spill choices are
	// arbitrary.
	analysis.FillLoop(f)
	analysis.FillCost(f)

	// The ARM64 register allocator reserves x15-x17 for emitter scratch
	// registers and x18/x29/x30 are not allocatable. Leave one extra GPR
	// of headroom for ABI copies and address temporaries. FPRs v30/v31
	// are emitter scratch registers.
	// These limits are intentionally conservative. The allocator has more
	// physical registers available, but ABI copies and address temporaries
	// can consume a few extra registers after this pass.
	const allocGPR = 22
	const allocFPR = 28

	// Values that are live across a call cannot stay in caller-saved
	// registers. Spill them unconditionally so the call cannot clobber them.
	markLiveAcrossCalls(f)

	// We need 2 masks: GPR and FPR
	masks := [2]util.BitSet{
		util.NewBitSet(f.NTmp),
		util.NewBitSet(f.NTmp),
	}
	for i := range f.Temps {
		if f.Temps[i].Cls.IsFloat() {
			masks[1].Set(uint32(i))
		} else {
			masks[0].Set(uint32(i))
		}
	}

	// The register allocator pre-assigns registers to values that are
	// live-out of a block but not live-in. Ensure that live-in values plus
	// those pre-assigned live-out values still fit in the register file.
	spillBoundaryPressure(f, masks, [2]int{allocGPR, allocFPR})

	// Process blocks in RPO backwards
	for i := len(f.Blocks) - 1; i >= 0; i-- {
		b := f.Blocks[i]

		// Initial live set at the end of block
		live := util.NewBitSet(f.NTmp)
		live.Copy(b.Out)

		// Limit the initial live set
		limit(f, live, masks[0], allocGPR)
		limit(f, live, masks[1], allocFPR)

		// b.Out is updated to reflect only register-assigned temps
		b.Out.Copy(live)

		// Process instructions backwards
		for j := len(b.Ins) - 1; j >= 0; j-- {
			ins := &b.Ins[j]

			// Definition kills liveness
			if ins.To.IsTmp() {
				live.Clear(ins.To.Val)
			}

			// Arguments add to liveness
			for _, arg := range ins.Arg {
				if arg.IsTmp() {
					live.Set(arg.Val)
				}
			}

			// After each instruction, we must ensure pressure is within limits
			limit(f, live, masks[0], allocGPR)
			limit(f, live, masks[1], allocFPR)
		}

		// b.In is updated
		b.In.Copy(live)
	}

	// Assign a unique frame slot to every spilled temporary. Reusing Slots
	// would make unrelated values overwrite each other.
	nextSlot := 0
	for i := range f.Temps {
		if f.Temps[i].Slot != -1 {
			f.Temps[i].Slot = nextSlot
			nextSlot++
		}
	}

	// Spilled temporaries no longer participate in register liveness; their
	// reloaded copies are short-lived and confined to one block.
	for i := range f.Temps {
		if f.Temps[i].Slot == -1 {
			continue
		}
		for _, b := range f.Blocks {
			b.In.Clear(uint32(i))
			b.Out.Clear(uint32(i))
		}
	}

	rewriteSpills(f)
	lowerAllocs(f)
}

// lowerAllocs turns constant-sized alloc instructions into frame-relative
// address copies. Spill slots occupy the first part of the frame; alloc
// blocks are laid out below them.
//
// Example:
//
//	%p =l alloc8 16
//
// becomes an Ocopy from an RFrame address:
//
//	%p = copy frame(dist)
//
// where frame(dist) is x29 - dist. The block occupies [x29-dist,
// x29-dist+16). Aligning the distance keeps the pointer properly aligned.
func lowerAllocs(f *ir.Function) {
	maxSlot := -1
	for _, tmp := range f.Temps {
		if tmp.Slot > maxSlot {
			maxSlot = tmp.Slot
		}
	}
	spillBytes := (maxSlot + 1) * 8
	base := (spillBytes + 15) &^ 15
	offset := 0

	for _, b := range f.Blocks {
		for i := range b.Ins {
			ins := &b.Ins[i]
			var align, size int
			switch ins.Op {
			case ir.Oalloc4:
				align = 4
			case ir.Oalloc8:
				align = 8
			case ir.Oalloc16:
				align = 16
			default:
				continue
			}
			size = constantInt(f, ins.Arg[0])
			if size <= 0 {
				continue
			}
			offset = (offset + align - 1) &^ (align - 1)
			slotSize := (size + align - 1) &^ (align - 1)
			dist := base + offset + slotSize
			*ins = ir.Instruction{
				Op:  ir.Ocopy,
				Cls: ir.Kl,
				To:  ins.To,
				Arg: [3]ir.Ref{{Kind: ir.RFrame, Val: uint32(dist)}},
			}
			offset += slotSize
		}
	}
	f.FrameSize = base + offset
}

// constantInt reads a constant alloc size. Non-constant sizes are handled by
// the emitter at run time, so this returns -1 for them.
func constantInt(f *ir.Function, r ir.Ref) int {
	switch r.Kind {
	case ir.RCon:
		if int(r.Val) < len(f.Constants) {
			return int(f.Constants[r.Val].Val)
		}
	case ir.RInt:
		return int(int32(r.Val))
	}
	return -1
}

// markLiveAcrossCalls marks every value whose live range crosses an Ocall
// or an Otlsaddr operation. Such values must be stored to the stack because
// the callee (or the TLS bootstrap) may clobber caller-saved registers.
//
// A call result is defined by the call itself and is therefore not marked.
func markLiveAcrossCalls(f *ir.Function) {
	for _, b := range f.Blocks {
		for callIdx := range b.Ins {
			op := b.Ins[callIdx].Op
			if op != ir.Ocall && op != ir.Otlsaddr {
				continue
			}
			usedAfter := make(map[uint32]bool)
			for j := callIdx + 1; j < len(b.Ins); j++ {
				for _, arg := range b.Ins[j].Arg {
					if arg.IsTmp() {
						usedAfter[arg.Val] = true
					}
				}
			}
			if b.Jmp.Arg.IsTmp() {
				usedAfter[b.Jmp.Arg.Val] = true
			}
			for t := uint32(0); t < f.NTmp; t++ {
				if b.Out.Has(t) {
					usedAfter[t] = true
				}
			}
			callTo := b.Ins[callIdx].To
			for t := range usedAfter {
				// The call result is defined by the call itself, so it is
				// not live across the call.
				if callTo.IsTmp() && t == callTo.Val {
					continue
				}
				if int(t) < len(f.Temps) && f.Temps[t].Slot == -1 {
					f.Temps[t].Slot = 0
				}
			}
		}
	}
}

// rewriteSpills replaces each spilled temporary with short-lived register
// temporaries:
//
//   - before an instruction, load each spilled argument from its slot;
//   - after a defining instruction, store the result into its slot;
//   - before a terminator, reload a spilled branch/return value.
//
// Newly created reload/store temporaries are marked Slot=-1 so the register
// allocator treats them as normal registers.
func rewriteSpills(f *ir.Function) {
	for _, b := range f.Blocks {
		var newIns []ir.Instruction
		for _, ins := range b.Ins {
			// 1. Reload spilled arguments
			for i := 0; i < 3; i++ {
				arg := ins.Arg[i]
				if arg.IsTmp() && f.Temps[arg.Val].Slot != -1 {
					// This arg is spilled. We must load it into a new short-lived temp.
					slot := f.Temps[arg.Val].Slot
					newTmp := f.NewTmp("reload", f.Temps[arg.Val].Cls)
					// Mark new temp as NOT spilled (it lives in register)
					f.Temps[newTmp.Val].Slot = -1

					// Insert Load: newTmp = Load Slot
					// We use RSlot references which are handled by emit.go.
					loadIns := ir.Instruction{
						Op:  ir.Oload,
						Cls: f.Temps[arg.Val].Cls,
						To:  newTmp,
						Arg: [3]ir.Ref{ir.NewSlot(uint32(slot)), ir.Undef, ir.Undef},
					}
					// Handle floating point load if necessary (Oload works for both GPR/FPR in emit.go based on Cls)
					newIns = append(newIns, loadIns)

					// Replace usage
					ins.Arg[i] = newTmp
				}
			}

			// Add the (possibly modified) instruction
			newIns = append(newIns, ins)

			// 2. Store spilled result. The defining instruction writes to a
			// fresh short-lived temporary; that temporary is then stored.
			if ins.To.IsTmp() && f.Temps[ins.To.Val].Slot != -1 {
				origTmp := ins.To
				cls := f.Temps[origTmp.Val].Cls
				slot := f.Temps[origTmp.Val].Slot
				newTmp := f.NewTmp("spill", cls)
				f.Temps[newTmp.Val].Slot = -1

				newIns[len(newIns)-1].To = newTmp

				var storeOp ir.Opcode
				switch cls {
				case ir.Kw:
					storeOp = ir.Ostorew
				case ir.Kl:
					storeOp = ir.Ostorel
				case ir.Ks:
					storeOp = ir.Ostores
				case ir.Kd:
					storeOp = ir.Ostored
				default:
					storeOp = ir.Ostorel
				}

				storeIns := ir.Instruction{
					Op:  storeOp,
					Cls: cls,
					Arg: [3]ir.Ref{newTmp, ir.NewSlot(uint32(slot)), ir.Undef},
				}
				newIns = append(newIns, storeIns)
			}
		}

		// Jump arguments are uses too. Reload a spilled condition/return
		// value after the block body, immediately before the terminator.
		if b.Jmp.Arg.IsTmp() && f.Temps[b.Jmp.Arg.Val].Slot != -1 {
			cls := f.Temps[b.Jmp.Arg.Val].Cls
			slot := f.Temps[b.Jmp.Arg.Val].Slot
			newTmp := f.NewTmp("reload", cls)
			f.Temps[newTmp.Val].Slot = -1
			newIns = append(newIns, ir.Instruction{
				Op:  ir.Oload,
				Cls: cls,
				To:  newTmp,
				Arg: [3]ir.Ref{ir.NewSlot(uint32(slot)), ir.Undef, ir.Undef},
			})
			b.Jmp.Arg = newTmp
		}

		b.Ins = newIns
	}
}

// spillBoundaryPressure protects the block-boundary case where the
// allocator pre-assigns registers to live-out values that are defined in the
// block. Those pre-assigned registers plus live-in values must fit together.
// The pass spills some live-out-only values until the union fits.
func spillBoundaryPressure(f *ir.Function, masks [2]util.BitSet, limits [2]int) {
	for _, b := range f.Blocks {
		for m := range masks {
			in := util.NewBitSet(f.NTmp)
			in.Copy(b.In)
			in.Intersect(masks[m])

			out := util.NewBitSet(f.NTmp)
			out.Copy(b.Out)
			out.Intersect(masks[m])
			out.Diff(in)

			excess := int(in.Count()) + int(out.Count()) - limits[m]
			if excess <= 0 {
				continue
			}
			for t := uint32(0); t < f.NTmp && excess > 0; t++ {
				if !out.Has(t) {
					continue
				}
				if f.Temps[t].Slot == -1 {
					f.Temps[t].Slot = 0
				}
				out.Clear(t)
				excess--
			}
		}
	}
}

// limit enforces a maximum number of register-resident temporaries in one
// class. Values that already have a slot are ignored. If the live set is too
// large, the cheapest values are selected as new spills.
func limit(f *ir.Function, live, mask util.BitSet, k int) {
	// Temporaries that are already assigned a stack slot do not consume
	// registers anymore; their uses are reloaded by rewriteSpills.
	for t := uint32(0); t < f.NTmp; t++ {
		if f.Temps[t].Slot != -1 {
			live.Clear(t)
		}
	}

	inMask := util.NewBitSet(f.NTmp)
	inMask.Copy(live)
	inMask.Intersect(mask)

	count := inMask.Count()
	if count <= uint32(k) {
		return
	}

	// We need to spill 'count - k' temporaries with the lowest cost
	var candidates []uint32
	for t := uint32(0); t < f.NTmp; t++ {
		if inMask.Has(t) {
			candidates = append(candidates, t)
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		return f.Temps[candidates[i]].Cost < f.Temps[candidates[j]].Cost
	})

	toSpill := count - uint32(k)
	for i := uint32(0); i < toSpill; i++ {
		t := candidates[i]
		live.Clear(t)
		// Mark as spilled
		if f.Temps[t].Slot == -1 {
			f.Temps[t].Slot = 0 // Will be assigned real offset later
		}
	}
}
