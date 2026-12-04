package codegen

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/arch"
	"github.com/ugurkorkmaz/qbe-go/ir"
	"github.com/ugurkorkmaz/qbe-go/util"
)

// RegAllocator maps SSA temporaries to physical registers.
// It is a local, backward-scan allocator. Values that are live across block
// boundaries are seeded from GlobalTR, which is updated as blocks are
// processed.
type RegAllocator struct {
	F        *ir.Function
	Target   arch.Target
	GlobalTR map[uint32]int // temp ID -> last known physical register
}

// NewRegAllocator creates an allocator for one function and target.
func NewRegAllocator(f *ir.Function, t arch.Target) *RegAllocator {
	return &RegAllocator{
		F:        f,
		Target:   t,
		GlobalTR: make(map[uint32]int),
	}
}

// RegState is the allocator's view while scanning one block backwards.
//
//	TtoR maps a temp to its current register.
//	RtoT maps a register back to the temp that owns it.
//	Live contains the registers currently reserved.
type RegState struct {
	TtoR map[uint32]int
	RtoT map[int]uint32
	Live util.BitSet
}

// Allocate runs two dry passes to propagate register hints across blocks,
// then one real pass that rewrites temporaries to physical registers and
// records callee-saved registers.
func (ra *RegAllocator) Allocate() {
	liveAcrossCalls := ra.findGlobalLiveAcrossCalls()
	for i := 0; i < 2; i++ {
		for _, b := range ra.F.Blocks {
			ra.allocBlock(b, liveAcrossCalls, true)
		}
	}
	ra.F.CalleeSaved = nil
	for _, b := range ra.F.Blocks {
		ra.allocBlock(b, liveAcrossCalls, false)
	}
}

// findGlobalLiveAcrossCalls marks values that survive a call or TLS address
// lookup. Such values must not be placed in caller-saved registers unless
// they are explicitly spilled. (TLS address lookup clobbers caller-saved
// registers even though it is not an Ocall.)
func (ra *RegAllocator) findGlobalLiveAcrossCalls() map[uint32]bool {
	global := make(map[uint32]bool)
	for _, b := range ra.F.Blocks {
		for callIdx, ins := range b.Ins {
			if ins.Op != ir.Ocall && ins.Op != ir.Otlsaddr {
				continue
			}
			usedAfter := make(map[uint32]bool)
			for j := callIdx + 1; j < len(b.Ins); j++ {
				for n := 0; n < 3; n++ {
					if b.Ins[j].Arg[n].IsTmp() {
						usedAfter[b.Ins[j].Arg[n].Val] = true
					}
				}
			}
			if b.Jmp.Arg.IsTmp() {
				usedAfter[b.Jmp.Arg.Val] = true
			}
			for t := uint32(0); t < ra.F.NTmp; t++ {
				if b.Out.Has(t) {
					usedAfter[t] = true
				}
			}
			for t := range usedAfter {
				global[t] = true
			}
		}
	}
	return global
}

// allocBlock scans one block from last instruction to first.
//
// Why backwards? A value's last use is encountered before its definition.
// The allocator can reserve a register at the use and keep it until it sees
// the definition, which is exactly the live range of the value.
//
// dryRun=true computes hints/callee-saved information without rewriting IR.
func (ra *RegAllocator) allocBlock(b *ir.Block, globalLiveAcrossCalls map[uint32]bool, dryRun bool) {
	state := &RegState{
		TtoR: make(map[uint32]int),
		RtoT: make(map[int]uint32),
		Live: util.NewBitSet(ra.F.NTmp + 64),
	}
	state.Live.Reset()

	// Physical registers used as inputs are not represented by temporaries,
	// so liveness does not reserve them. Parameter copies are a common case:
	// x0..x7 must stay live until their copies at the top of the block, or a
	// later temporary can be assigned one of them and overwrite the incoming
	// argument.
	physIn, physUses := blockPhysicalInputs(b)
	// A single incoming register cannot be overwritten by another incoming
	// argument. Reserve only when multiple physical inputs are live, where a
	// destination register can otherwise clobber a later parameter copy.
	reservePhysical := len(physIn) > 1
	if reservePhysical {
		for reg := range physIn {
			ra.takeReg(state, 0, reg)
		}
	}

	// If a live-in value had a preferred incoming register but the allocator
	// had to choose another one, a copy at block entry fixes the mismatch.
	type remap struct {
		tid      uint32
		old, new int
	}
	var remaps []remap

	// 1. Seed with GlobalTR for live-in temps
	for t := uint32(0); t < ra.F.NTmp; t++ {
		if b.In.Has(t) {
			favReg := -1
			if gr, found := ra.GlobalTR[t]; found {
				favReg = gr
			}
			reg := ra.assign(state, t, favReg, globalLiveAcrossCalls[t], -1)
			if !dryRun && favReg != -1 && favReg != reg {
				remaps = append(remaps, remap{t, favReg, reg})
			}
			ra.GlobalTR[t] = reg
		}
	}

	// 2. Pre-assign live-out temps so we don't pick their registers for other uses
	for t := uint32(0); t < ra.F.NTmp; t++ {
		if b.Out.Has(t) && !b.In.Has(t) {
			// This temp is defined in this block and live-out.
			// Check if we already have a suggestion for it from successors.
			if favReg, found := ra.GlobalTR[t]; found {
				if !state.Live.Has(uint32(favReg)) {
					ra.takeReg(state, t, favReg)
				}
			}
		}
	}

	// Process Jump argument
	if b.Jmp.Type == ir.Jjnz && b.Jmp.Arg.IsTmp() {
		tid := b.Jmp.Arg.Val
		reg, ok := state.TtoR[tid]
		if !ok {
			reg = ra.assign(state, tid, -1, globalLiveAcrossCalls[tid], -1)
		}
		if !dryRun {
			b.Jmp.Arg = ir.PhysicalReg(reg)
		}
	}

	for i := len(b.Ins) - 1; i >= 0; i-- {
		ins := &b.Ins[i]
		copyFav := -1
		if ins.To.IsTmp() {
			tid := ins.To.Val
			if reg, ok := state.TtoR[tid]; ok {
				if !dryRun {
					ins.To = ir.PhysicalReg(reg)
				}
				if ins.Op == ir.Ocopy {
					copyFav = reg
				}
				// A loop-carried value can be both live-in and redefined
				// in this block. Its incoming value is used before the
				// definition, so the same register must stay reserved for
				// the whole block.
				if !b.In.Has(tid) {
					ra.freeReg(state, tid, reg)
				}
			} else {
				forbidden := ra.getForbidden(ins, state)
				fav := -1
				if ins.Op == ir.Ocopy && ins.Arg[0].Kind == ir.RReg {
					fav = int(ins.Arg[0].Val)
				}
				reg := ra.assign(state, tid, fav, globalLiveAcrossCalls[tid], forbidden)
				if !dryRun {
					ins.To = ir.PhysicalReg(reg)
				}
				if ins.Op == ir.Ocopy {
					copyFav = reg
				}
				if !b.In.Has(tid) {
					ra.freeReg(state, tid, reg)
				}
			}
		} else if ins.To.Kind == ir.RReg {
			if ins.Op == ir.Ocopy {
				copyFav = int(ins.To.Val)
			}
			ra.freeReg(state, 0, int(ins.To.Val))
		}
		for n := 0; n < 3; n++ {
			arg := &ins.Arg[n]
			if arg.IsTmp() {
				tid := arg.Val
				reg, ok := state.TtoR[tid]
				if !ok {
					fav := -1
					if ins.Op == ir.Ocopy && copyFav >= 0 {
						fav = copyFav
					}
					reg = ra.assign(state, tid, fav, globalLiveAcrossCalls[tid], -1)
				}
				if !dryRun {
					*arg = ir.PhysicalReg(reg)
				}
			} else if arg.Kind == ir.RReg {
				reg := int(arg.Val)
				ra.takeReg(state, 0, reg)
				if reservePhysical && physUses[reg] > 0 {
					physUses[reg]--
					if physUses[reg] == 0 {
						ra.freeReg(state, 0, reg)
					}
				}
			}
		}
	}

	if !dryRun && len(remaps) > 0 {
		var fixups []ir.Instruction
		for _, r := range remaps {
			fixups = append(fixups, ir.Instruction{
				Op: ir.Ocopy, Cls: ra.F.Temps[r.tid].Cls,
				To: ir.PhysicalReg(r.new), Arg: [3]ir.Ref{ir.PhysicalReg(r.old), ir.Undef, ir.Undef},
			})
		}
		b.Ins = append(fixups, b.Ins...)
	}
	for t := uint32(0); t < ra.F.NTmp; t++ {
		if b.Out.Has(t) {
			if reg, ok := state.TtoR[t]; ok {
				ra.GlobalTR[t] = reg
			}
		}
	}
}

// blockPhysicalInputs returns physical registers that are live on entry to a
// block (used before being defined) and the number of input uses of every
// physical register in the block.
func blockPhysicalInputs(b *ir.Block) (map[int]bool, map[int]int) {
	defined := make(map[int]bool)
	liveIn := make(map[int]bool)
	uses := make(map[int]int)

	noteUse := func(r ir.Ref) {
		if r.Kind != ir.RReg {
			return
		}
		reg := int(r.Val)
		uses[reg]++
		if !defined[reg] {
			liveIn[reg] = true
		}
	}

	for i := range b.Ins {
		ins := &b.Ins[i]
		for _, arg := range ins.Arg {
			noteUse(arg)
		}
		if ins.To.Kind == ir.RReg {
			defined[int(ins.To.Val)] = true
		}
	}
	noteUse(b.Jmp.Arg)

	return liveIn, uses
}

// getForbidden returns a register that cannot be used for the result because
// it already holds one of the instruction's inputs. This prevents the
// emitter from overwriting an operand while producing the result.
func (ra *RegAllocator) getForbidden(ins *ir.Instruction, state *RegState) int {
	for n := 0; n < 3; n++ {
		if ins.Arg[n].IsTmp() {
			if r, ok := state.TtoR[ins.Arg[n].Val]; ok {
				return r
			}
		} else if ins.Arg[n].Kind == ir.RReg {
			return int(ins.Arg[n].Val)
		}
	}
	return -1
}

// assign chooses a register for tid.
//
// Preference order is:
//   - the caller's favourite register (copy coalescing / block hints),
//   - callee-saved registers, so call-clobbering is less likely,
//   - caller-saved registers,
//   - argument registers.
//
// calleeSavedOnly is accepted for future policy tightening; at the moment the
// list order already strongly prefers callee-saved registers.
func (ra *RegAllocator) assign(state *RegState, tid uint32, fav int, calleeSavedOnly bool, forbidden int) int {
	cls := ra.F.Temps[tid].Cls
	var regs []int
	if cls.IsFloat() {
		// Prefer caller-saved FPRs first. Values live across calls were
		// already spilled by the spill pass, so using v8-v15 would only add
		// unnecessary save/restore traffic. v30/v31 are emitter scratch.
		fpr0 := ra.Target.FPR0()
		for r := 16; r <= 29; r++ {
			regs = append(regs, fpr0+r)
		}
		for r := 0; r <= 7; r++ {
			regs = append(regs, fpr0+r)
		}
		for r := 8; r <= 15; r++ {
			regs = append(regs, fpr0+r)
		}
	} else {
		// Prefer caller-saved registers. Call-live values are spilled before
		// allocation, so avoiding callee-saved first reduces prologue and
		// epilogue save/restore code. x14-x17 are emitter scratch, x18 is
		// reserved by the platform ABI, and x29/x30 are FP/LR.
		regs = []int{8, 9, 10, 11, 12, 13, 0, 1, 2, 3, 4, 5, 6, 7, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28}
	}
	if fav != -1 && fav != forbidden && !state.Live.Has(uint32(fav)) {
		return ra.takeReg(state, tid, fav)
	}
	for _, r := range regs {
		if r != forbidden && !state.Live.Has(uint32(r)) {
			return ra.takeReg(state, tid, r)
		}
	}
	panic(fmt.Sprintf("Register pressure too high! tid=%d cls=%v live=%d regs=%v", tid, cls, state.Live.Count(), regs))
}

// takeReg reserves reg for tid and records it as a hint for other blocks.
// Callee-saved registers are remembered so the emitter can save/restore
// them in the prologue/epilogue.
func (ra *RegAllocator) takeReg(state *RegState, tid uint32, reg int) int {
	state.TtoR[tid] = reg
	state.RtoT[reg] = tid
	state.Live.Set(uint32(reg))
	if tid != 0 {
		ra.GlobalTR[tid] = reg
		fpr0 := ra.Target.FPR0()
		if (reg >= 19 && reg <= 28) || (reg >= fpr0+8 && reg <= fpr0+15) {
			ra.recordCalleeSaved(reg)
		}
	}
	return reg
}

// recordCalleeSaved adds reg once to Function.CalleeSaved.
func (ra *RegAllocator) recordCalleeSaved(reg int) {
	for _, r := range ra.F.CalleeSaved {
		if r == reg {
			return
		}
	}
	ra.F.CalleeSaved = append(ra.F.CalleeSaved, reg)
}

// freeReg releases a register after its live range ends. tid is usually the
// temporary that owned it; tid 0 is used for physical register placeholders.
func (ra *RegAllocator) freeReg(state *RegState, tid uint32, reg int) {
	delete(state.TtoR, tid)
	delete(state.RtoT, reg)
	state.Live.Clear(uint32(reg))
}
