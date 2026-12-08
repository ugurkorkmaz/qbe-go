package codegen

import (
	"math/bits"
	"sort"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/arch"
	"github.com/ugurkorkmaz/qbe-go/ir"
	"github.com/ugurkorkmaz/qbe-go/util"
)

// Spill inserts stack traffic so register pressure stays inside the target's
// limits.
//
// The pass:
//  1. spills the excess of values live across calls over the callee-saved
//     budget;
//  2. limits register pressure block by block;
//  3. reuses frame slots for spilled values with disjoint live ranges;
//  4. rewrites definitions/uses into stores, loads, and cached reloads.
func Spill(f *ir.Function, target arch.Target) {
	for i := range f.Temps {
		f.Temps[i].Slot = -1
	}

	analysis.FillLoop(f)
	analysis.FillCost(f)
	regs := target.Registers()

	spillCallLiveOverflow(f, regs.CallLiveGPR, regs.CallLiveFPR)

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

	spillBoundaryPressure(f, masks, [2]int{regs.GPRSpillLimit, regs.FPRSpillLimit})

	live := util.NewBitSet(f.NTmp)
	for i := len(f.Blocks) - 1; i >= 0; i-- {
		b := f.Blocks[i]
		live.Reset()
		live.Copy(b.Out)
		limit(f, live, masks[0], regs.GPRSpillLimit)
		limit(f, live, masks[1], regs.FPRSpillLimit)
		b.Out.Copy(live)

		for j := len(b.Ins) - 1; j >= 0; j-- {
			ins := &b.Ins[j]
			if ins.To.IsTmp() {
				live.Clear(ins.To.Val)
			}
			for _, arg := range ins.Arg {
				if arg.IsTmp() {
					live.Set(arg.Val)
				}
			}
			limit(f, live, masks[0], regs.GPRSpillLimit)
			limit(f, live, masks[1], regs.FPRSpillLimit)
		}
		b.In.Copy(live)
	}

	assignSpillSlots(f)

	spilled := false
	for i := range f.Temps {
		if f.Temps[i].Slot != -1 {
			spilled = true
			break
		}
	}
	if !spilled {
		lowerAllocs(f)
		return
	}

	for i := range f.Temps {
		if f.Temps[i].Slot == -1 {
			continue
		}
		for _, b := range f.Blocks {
			b.In.Clear(uint32(i))
			b.Out.Clear(uint32(i))
		}
	}

	gprCache := regs.GPRSpillLimit / 4
	if gprCache < 1 {
		gprCache = 1
	}
	fprCache := regs.FPRSpillLimit / 4
	if fprCache < 1 {
		fprCache = 1
	}
	rewriteSpills(f, gprCache, fprCache)
	lowerAllocs(f)
}

// assignSpillSlots colors spilled temporaries with disjoint live ranges into
// the same frame slots. The old implementation allocated a unique slot for
// every spilled value, leaving large unused holes in the frame.
func assignSpillSlots(f *ir.Function) {
	var spilled []uint32
	for t := uint32(0); t < f.NTmp; t++ {
		if f.Temps[t].Slot != -1 {
			spilled = append(spilled, t)
		}
	}
	if len(spilled) == 0 {
		return
	}

	index := make(map[uint32]int, len(spilled))
	for i, t := range spilled {
		index[t] = i
	}
	interfere := make([]util.BitSet, len(spilled))
	for i := range interfere {
		interfere[i] = util.NewBitSet(uint32(len(spilled)))
	}

	// Recompute liveness without the pressure caps. Two spilled values can
	// share a slot only if they are never simultaneously live.
	analysis.Liveness(f)
	noteInterference := func(live *util.BitSet) {
		var ids []int
		for _, t := range spilled {
			if live.Has(t) {
				ids = append(ids, index[t])
			}
		}
		for i := 0; i < len(ids); i++ {
			for j := i + 1; j < len(ids); j++ {
				interfere[ids[i]].Set(uint32(ids[j]))
				interfere[ids[j]].Set(uint32(ids[i]))
			}
		}
	}

	live := util.NewBitSet(f.NTmp)
	for _, b := range f.Blocks {
		live.Reset()
		live.Copy(b.Out)
		if b.Jmp.Arg.IsTmp() {
			live.Set(b.Jmp.Arg.Val)
		}
		noteInterference(&live)
		for j := len(b.Ins) - 1; j >= 0; j-- {
			ins := &b.Ins[j]
			if ins.To.IsTmp() {
				live.Clear(ins.To.Val)
			}
			for _, arg := range ins.Arg {
				if arg.IsTmp() {
					live.Set(arg.Val)
				}
			}
			noteInterference(&live)
		}
		noteInterference(&b.In)
	}

	slotColors := make([]int, len(spilled))
	for i := range slotColors {
		slotColors[i] = -1
	}
	for i := range spilled {
		used := make(map[int]bool)
		for j := range spilled {
			if interfere[i].Has(uint32(j)) && slotColors[j] >= 0 {
				used[slotColors[j]] = true
			}
		}
		slot := 0
		for used[slot] {
			slot++
		}
		slotColors[i] = slot
	}
	for i, t := range spilled {
		f.Temps[t].Slot = slotColors[i]
	}
}

// lowerAllocs turns constant-sized alloc instructions into frame-relative
// address copies. Spill slots occupy the first part of the frame; alloc
// blocks are laid out below them.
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

// spillCallLiveOverflow keeps the accurate set of values live across calls or
// TLS lookups within the callee-saved budget. Keeping a call-live value in a
// callee-saved register is usually cheaper than spilling it, but a function
// with many simultaneous call-live values still has to spill the excess.
func spillCallLiveOverflow(f *ir.Function, gprLimit, fprLimit int) {
	live := util.NewBitSet(f.NTmp)
	for _, b := range f.Blocks {
		live.Reset()
		live.Copy(b.Out)
		if b.Jmp.Arg.IsTmp() {
			live.Set(b.Jmp.Arg.Val)
		}

		for j := len(b.Ins) - 1; j >= 0; j-- {
			ins := &b.Ins[j]
			if ins.Op == ir.Ocall || ins.Op == ir.Otlsaddr {
				spillCallExcess(f, &live, ins.To, gprLimit, fprLimit)
			}
			if ins.To.IsTmp() {
				live.Clear(ins.To.Val)
			}
			for _, arg := range ins.Arg {
				if arg.IsTmp() {
					live.Set(arg.Val)
				}
			}
		}
	}
}

func spillCallExcess(f *ir.Function, live *util.BitSet, callTo ir.Ref, gprLimit, fprLimit int) {
	var gpr, fpr []uint32
	for t := uint32(0); t < f.NTmp; t++ {
		if !live.Has(t) || f.Temps[t].Slot != -1 {
			continue
		}
		if callTo.IsTmp() && callTo.Val == t {
			// A call result is produced at the call, not live across it.
			continue
		}
		if f.Temps[t].Cls.IsFloat() {
			fpr = append(fpr, t)
		} else {
			gpr = append(gpr, t)
		}
	}

	spillLowCost(f, gpr, gprLimit)
	spillLowCost(f, fpr, fprLimit)
}

func spillLowCost(f *ir.Function, temps []uint32, limit int) {
	if len(temps) <= limit {
		return
	}
	sort.Slice(temps, func(i, j int) bool {
		ci, cj := f.Temps[temps[i]].Cost, f.Temps[temps[j]].Cost
		if ci != cj {
			return ci < cj
		}
		return temps[i] < temps[j]
	})
	for _, t := range temps[:len(temps)-limit] {
		f.Temps[t].Slot = 0
	}
}

// rewriteSpills replaces spilled temporaries with short-lived register
// temporaries. Reloads are cached within a block until a call or a
// redefinition, so consecutive uses do not repeatedly read the same slot.
func rewriteSpills(f *ir.Function, gprCap, fprCap int) {
	for _, b := range f.Blocks {
		newIns := make([]ir.Instruction, 0, len(b.Ins))
		cache := make(map[uint32]ir.Ref)
		cachedGPR, cachedFPR := 0, 0
		noteCached := func(t uint32, r ir.Ref) {
			if _, ok := cache[t]; ok {
				cache[t] = r
				return
			}
			cache[t] = r
			if f.Temps[t].Cls.IsFloat() {
				cachedFPR++
			} else {
				cachedGPR++
			}
			if cachedGPR > gprCap || cachedFPR > fprCap {
				clear(cache)
				cachedGPR, cachedFPR = 0, 0
			}
		}

		reload := func(t uint32) ir.Ref {
			if r, ok := cache[t]; ok {
				return r
			}
			slot := f.Temps[t].Slot
			cls := f.Temps[t].Cls
			tmp := f.NewTmp("reload", cls)
			f.Temps[tmp.Val].Slot = -1
			newIns = append(newIns, ir.Instruction{
				Op:  ir.Oload,
				Cls: cls,
				To:  tmp,
				Arg: [3]ir.Ref{ir.NewSlot(uint32(slot)), ir.Undef, ir.Undef},
			})
			noteCached(t, tmp)
			return tmp
		}

		for _, ins := range b.Ins {
			for i := 0; i < 3; i++ {
				arg := ins.Arg[i]
				if arg.IsTmp() && f.Temps[arg.Val].Slot != -1 {
					ins.Arg[i] = reload(arg.Val)
				}
			}

			newIns = append(newIns, ins)

			// Calls and TLS lookup may clobber every cached caller-saved
			// value. The call result is cached after this barrier.
			if ins.Op == ir.Ocall || ins.Op == ir.Otlsaddr {
				clear(cache)
				cachedGPR, cachedFPR = 0, 0
			}

			if ins.To.IsTmp() && f.Temps[ins.To.Val].Slot != -1 {
				origTmp := ins.To
				cls := f.Temps[origTmp.Val].Cls
				slot := f.Temps[origTmp.Val].Slot
				tmp := f.NewTmp("spill", cls)
				f.Temps[tmp.Val].Slot = -1
				newIns[len(newIns)-1].To = tmp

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
				newIns = append(newIns, ir.Instruction{
					Op:  storeOp,
					Cls: cls,
					Arg: [3]ir.Ref{tmp, ir.NewSlot(uint32(slot)), ir.Undef},
				})
				noteCached(origTmp.Val, tmp)
			}
		}

		if b.Jmp.Arg.IsTmp() && f.Temps[b.Jmp.Arg.Val].Slot != -1 {
			b.Jmp.Arg = reload(b.Jmp.Arg.Val)
		}
		b.Ins = newIns
	}
}

func spillBoundaryPressure(f *ir.Function, masks [2]util.BitSet, limits [2]int) {
	var in, out = util.NewBitSet(f.NTmp), util.NewBitSet(f.NTmp)
	for _, b := range f.Blocks {
		for m := range masks {
			in.Copy(b.In)
			in.Intersect(masks[m])
			out.Copy(b.Out)
			out.Intersect(masks[m])

			// Values already spilled, for example because they cross a call,
			// do not consume the block-boundary register budget.
			clearSpilled(f, &in)
			clearSpilled(f, &out)
			out.Diff(in)

			// In and Out are live at opposite ends of the block, not at the
			// same program point. Summing them over-counts loop headers,
			// where the loop-carried inputs and the next values are often
			// disjoint register lifetimes. The instruction-level limit below
			// still catches any true peak inside the block.
			words := int(in.Count())
			if w := int(out.Count()); w > words {
				words = w
			}
			excess := words - limits[m]
			if excess <= 0 {
				continue
			}
			for wi, word := range out.Words {
				for word != 0 && excess > 0 {
					bit := bits.TrailingZeros64(word)
					t := uint32(wi*64 + bit)
					if t < f.NTmp {
						if f.Temps[t].Slot == -1 {
							f.Temps[t].Slot = 0
						}
						excess--
					}
					word &^= uint64(1) << uint(bit)
				}
			}
		}
	}
}

func clearSpilled(f *ir.Function, set *util.BitSet) {
	for wi, word := range set.Words {
		for word != 0 {
			bit := bits.TrailingZeros64(word)
			t := uint32(wi*64 + bit)
			if t < f.NTmp && f.Temps[t].Slot != -1 {
				set.Words[wi] &^= uint64(1) << uint(bit)
			}
			word &^= uint64(1) << uint(bit)
		}
	}
}

func limit(f *ir.Function, live, mask util.BitSet, k int) {
	var candidates []uint32
	count := uint32(0)
	for wi, word := range live.Words {
		for word != 0 {
			bit := bits.TrailingZeros64(word)
			t := uint32(wi*64 + bit)
			maskBit := uint64(1) << uint(bit)
			if t < f.NTmp {
				if f.Temps[t].Slot != -1 {
					live.Words[wi] &^= maskBit
				} else if wi < len(mask.Words) && mask.Words[wi]&maskBit != 0 {
					count++
					candidates = append(candidates, t)
				}
			}
			word &^= maskBit
		}
	}
	if count <= uint32(k) {
		return
	}

	sort.Slice(candidates, func(i, j int) bool {
		return f.Temps[candidates[i]].Cost < f.Temps[candidates[j]].Cost
	})

	toSpill := count - uint32(k)
	for i := uint32(0); i < toSpill; i++ {
		t := candidates[i]
		live.Clear(t)
		f.Temps[t].Slot = 0
	}
}

// SpillAdditional forces the selected temporaries into fresh frame slots
// without disturbing the frame layout already established by ABI lowering.
// It is the fallback path after register allocation fails: rewriting all
// allocations again can overwrite aggregate-return and vararg frame areas.
func SpillAdditional(f *ir.Function, target arch.Target, forced []uint32) {
	if len(forced) == 0 {
		return
	}
	regs := target.Registers()
	base := f.FrameSize
	if base%8 != 0 {
		base = (base + 7) &^ 7
	}
	slot := base / 8
	added := 0
	for _, t := range forced {
		if int(t) >= len(f.Temps) || f.Temps[t].Slot != -1 {
			continue
		}
		f.Temps[t].Slot = slot + added
		added++
	}
	if added == 0 {
		return
	}
	f.FrameSize = base + added*8
	gprCache := regs.GPRSpillLimit / 4
	if gprCache < 1 {
		gprCache = 1
	}
	fprCache := regs.FPRSpillLimit / 4
	if fprCache < 1 {
		fprCache = 1
	}
	rewriteSpills(f, gprCache, fprCache)
}
