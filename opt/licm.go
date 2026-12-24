package opt

import (
	analysis "github.com/ugurkorkmaz/qbe-go/analysis"
	ir "github.com/ugurkorkmaz/qbe-go/ir"
)

// LICM performs Loop-Invariant Code Motion, hoisting pure invariant
// instructions from natural loops to their preheaders.
func LICM(f *ir.Function) bool {
	if f.Start == nil || !analysis.IsSSA(f) {
		return false
	}

	// Recompute CFG analyses
	analysis.FillPreds(f)
	analysis.FillRPO(f)
	analysis.FillDom(f)

	// Find natural loops via back edges: for each block b, for each successor s
	// where s != nil && analysis.IsDom(s, b), that edge b->s is a back edge and s
	// is the loop header. Collect back-edge tails per header.
	type backEdge struct {
		tail *ir.Block
		hd   *ir.Block
	}
	var loopEntries map[*ir.Block][]*ir.Block // header -> tails
	loopEntries = make(map[*ir.Block][]*ir.Block)

	for _, b := range f.Blocks {
		for _, s := range []*ir.Block{b.S1, b.S2} {
			if s != nil && analysis.IsDom(s, b) {
				// b -> s is a back edge; b is the tail, s is the header
				loopEntries[s] = append(loopEntries[s], b)
			}
		}
	}

	// For each unique header, compute its natural loop body using
	// reverse-predecessor walk from each tail, stopping at the header.
	// The header is always included; the body is the union across all tails.
	var uniqueHeaders []*ir.Block
	seenH := make(map[*ir.Block]bool)
	for h := range loopEntries {
		if !seenH[h] {
			seenH[h] = true
			uniqueHeaders = append(uniqueHeaders, h)
		}
	}

	movedAny := false

	for _, header := range uniqueHeaders {
		// Build the natural loop body: header + all blocks reachable from
		// tails via reverse CFG predecessor traversal, stopping at the header.
		loopBlocks := collectNaturalLoop(header, loopEntries[header], f)

		// Find the preheader: the header must have exactly one predecessor
		// outside the loop, and that predecessor must have
		// Jmp.Type == ir.Jjmp, S1 == header, S2 == nil, and is not the
		// header itself. Otherwise skip that loop.
		preheader := findPreheader(f, header, loopBlocks)
		if preheader == nil {
			continue
		}

		// Build sets for tracking which temps are defined inside the loop
		inLoopDef := make(map[ir.Ref]bool) // temp -> defined inside loop
		for _, blk := range loopBlocks {
			for _, p := range blk.Phis {
				if p.To.IsTmp() {
					inLoopDef[p.To] = true
				}
			}
			for _, ins := range blk.Ins {
				if ins.To.IsTmp() {
					inLoopDef[ins.To] = true
				}
			}
		}

		// Identify movable instructions via fixpoint iteration.
		// An instruction is hoistable if:
		//   1. Its opcode is a pure non-trapping scalar op
		//   2. Every RTmp operand is defined outside the loop OR by another
		//      instruction already marked hoistable in this loop (fixpoint)
		//   3. Destination is RTmp
		//   4. No HasSideEffects()
		hoistable := make(map[ir.Ref]bool) // temp -> is hoistable

		changed := true
		for changed {
			changed = false
			// Iterate over a snapshot of current loop instructions
			// (we'll remove moved ones after the fixpoint)
			var loopInsns []ir.Instruction
			for _, blk := range loopBlocks {
				loopInsns = append(loopInsns, blk.Ins...)
			}
			for _, ins := range loopInsns {
				if hoistable[ins.To] {
					continue
				}
				if !ins.To.IsTmp() {
					continue
				}

				// Check opcode is pure non-trapping scalar op
				if !isPureScalarOp(ins.Op) {
					continue
				}

				// Check HasSideEffects
				if ins.HasSideEffects() {
					continue
				}

				// Check every RTmp operand
				allOpsOK := true
				for _, arg := range ins.Arg {
					if arg.Kind == ir.RTmp {
						// If this temp is defined inside the loop and not yet
						// marked hoistable, reject
						if inLoopDef[arg] && !hoistable[arg] {
							allOpsOK = false
							break
						}
						// Reject RSlot/RReg/RMem/RCall/unknown
						if arg.Kind == ir.RSlot || arg.Kind == ir.RReg ||
							arg.Kind == ir.RMem || arg.Kind == ir.RCall {
							allOpsOK = false
							break
						}
					}
					// Non-RTmp kinds (RCon, RInt, RUndef, RType, RSym, RArg, RFrame)
					// are allowed by default
				}

				if !allOpsOK {
					continue
				}

				hoistable[ins.To] = true
				changed = true
			}
		}

		// Collect which temps are marked hoistable, capturing instructions
		// BEFORE we remove them from original blocks.
		type hoistedIns struct {
			ins   ir.Instruction
			block *ir.Block
			index int
		}
		var toHoist []hoistedIns
		movedTemps := make(map[ir.Ref]bool)

		for _, blk := range loopBlocks {
			for i, ins := range blk.Ins {
				if hoistable[ins.To] {
					movedTemps[ins.To] = true
					toHoist = append(toHoist, hoistedIns{ins: ins, block: blk, index: i})
				}
			}
		}

		if len(movedTemps) == 0 {
			continue
		}

		// Remove moved instructions from their original blocks.
		// We must rebuild each block's Ins slice once, avoiding index-shift issues
		// when multiple instructions in the same block are moved. Sort toHoist by
		// index descending per block, or better: build new slices in one pass.
		// Group by block and rebuild.
		blockNewIns := make(map[*ir.Block][]ir.Instruction)

		for _, h := range toHoist {
			b := h.block
			if blockNewIns[b] == nil {
				blockNewIns[b] = make([]ir.Instruction, 0, len(b.Ins))
			}
		}

		// For each block that has moves, rebuild its instruction list
		for b := range blockNewIns {
			// Collect indices to move for this block
			var idxList []int
			for _, h := range toHoist {
				if h.block == b {
					idxList = append(idxList, h.index)
				}
			}
			// Sort indices descending so we can pop without affecting earlier indices
			sortedIdx := make([]int, len(idxList))
			copy(sortedIdx, idxList)
			// Build new slice filtering out moved indices
			movedSet := make(map[int]bool)
			for _, idx := range idxList {
				movedSet[idx] = true
			}
			newIns := make([]ir.Instruction, 0, len(b.Ins)-len(idxList))
			for i, ins := range b.Ins {
				if !movedSet[i] {
					newIns = append(newIns, ins)
				}
			}
			b.Ins = newIns
			blockNewIns[b] = newIns
		}

		// Collect hoistable instructions in RPO block order to preserve order.
		// f.Blocks is in RPO order after FillRPO. We iterate and collect from
		// loop blocks (only those in the natural loop).
		var hoistList []ir.Instruction
		seenLoopBlk := make(map[*ir.Block]bool)
		for _, blk := range loopBlocks {
			seenLoopBlk[blk] = true
		}

		// Build hoistByBlock mapping, preserving original order per block
		hoistByBlock := make(map[*ir.Block][]hoistedIns)
		for _, h := range toHoist {
			hoistByBlock[h.block] = append(hoistByBlock[h.block], h)
		}

		// Sort each block's hoist entries by original index (they should already
		// be in order from the scan, but sort explicitly to be safe)
		for _, entries := range hoistByBlock {
			// Simple insertion sort since the list is small
			for i := 1; i < len(entries); i++ {
				j := i
				for j > 0 && entries[j].index < entries[j-1].index {
					entries[j], entries[j-1] = entries[j-1], entries[j]
					j--
				}
			}
		}

		// Iterate f.Blocks in RPO order and append hoistable instructions
		for _, rb := range f.Blocks {
			if !seenLoopBlk[rb] {
				continue
			}
			if inses, ok := hoistByBlock[rb]; ok {
				for _, h := range inses {
					insCopy := h.ins
					hoistList = append(hoistList, insCopy)
				}
			}
		}

		// Append hoistable instructions to preheader, before its terminator.
		// Find the preheader's index in f.Blocks
		preheadIdx := -1
		for i, b := range f.Blocks {
			if b == preheader {
				preheadIdx = i
				break
			}
		}

		if preheadIdx >= 0 && preheadIdx < len(f.Blocks) {
			// Insert hoistable instructions before the terminator
			existing := f.Blocks[preheadIdx].Ins
			newInsns := make([]ir.Instruction, len(existing)+len(hoistList))
			copy(newInsns, existing)
			copy(newInsns[len(existing):], hoistList)
			f.Blocks[preheadIdx].Ins = newInsns
		}

		// Recompute uses after moving
		analysis.FillUse(f)

		movedAny = true
	}

	return movedAny
}

// collectNaturalLoop gathers all blocks in the natural loop headed at `header`,
// given a list of back-edge tails. It includes the header and all blocks that
// are reachable from the tails via reverse CFG predecessor traversal, stopping
// when the header would be left. The header is always included.
func collectNaturalLoop(header *ir.Block, tails []*ir.Block, f *ir.Function) []*ir.Block {
	var result []*ir.Block
	visited := make(map[*ir.Block]bool)

	// Header is always in the loop
	visited[header] = true
	result = append(result, header)

	// For each tail, walk reverse predecessors, adding blocks stopping at the header
	for _, tail := range tails {
		var walk func(b *ir.Block)
		walk = func(b *ir.Block) {
			if b == nil || visited[b] {
				return
			}
			visited[b] = true
			result = append(result, b)

			// Walk predecessors; stop if we'd go outside the loop.
			// The loop body consists of blocks reachable from the tail via
			// predecessors without passing through the header (other than as the
			// final step). Since we walked from the tail, we naturally stop when
			// we try to visit the header again.
			for _, p := range b.Pred {
				walk(p)
			}
		}
		walk(tail)
	}

	return result
}

// findPreheader finds the preheader for the given loop header and loop body.
// Returns nil if a valid preheader cannot be found.
func findPreheader(f *ir.Function, header *ir.Block, loopBlocks []*ir.Block) *ir.Block {
	// Count predecessors of header that are outside the loop
	outsidePreds := 0
	var outsidePred *ir.Block
	for _, p := range header.Pred {
		inside := false
		for _, lb := range loopBlocks {
			if p == lb {
				inside = true
				break
			}
		}
		if !inside {
			outsidePreds++
			outsidePred = p
		}
	}

	if outsidePreds != 1 {
		return nil
	}

	if outsidePred == nil || outsidePred == header {
		return nil
	}

	// Verify preheader conditions
	if outsidePred.Jmp.Type != ir.Jjmp {
		return nil
	}
	if outsidePred.S1 != header {
		return nil
	}
	if outsidePred.S2 != nil {
		return nil
	}

	return outsidePred
}

// isPureScalarOp reports whether the opcode is a pure non-trapping scalar
// arithmetic or logical operation that can be hoisted in LICM.
func isPureScalarOp(op ir.Opcode) bool {
	// Pure arithmetic/logical ops
	switch op {
	case ir.Oadd, ir.Osub, ir.Oneg, ir.Omul, ir.Oand, ir.Oor, ir.Oxor,
		ir.Osar, ir.Oshr, ir.Oshl:
		return true
	}

	// All comparison opcodes (Oceq*/Ocne*/Ocs*/Ocu*/Oco*/Ocuo/)
	// Carefully ordered to avoid duplicate cases
	switch op {
	case ir.Oceqw, ir.Ocnew, ir.Ocsgew, ir.Ocsgtw, ir.Ocslew, ir.Ocsltw,
		ir.Ocugew, ir.Ocugtw, ir.Oculew, ir.Ocultw,
		ir.Oceql, ir.Ocnel, ir.Ocsgtl, ir.Ocslel, ir.Ocsltl,
		ir.Oclts,
		ir.Ocugel, ir.Ocugtl, ir.Oculel,
		ir.Oceqs, ir.Ocges, ir.Ocgts, ir.Ocles, ir.Ocnes,
		ir.Ocos, ir.Ocuos,
		ir.Oceqd, ir.Ocged, ir.Ocgtd, ir.Ocled, ir.Ocltd, ir.Ocned,
		ir.Ocod, ir.Ocuod:
		return true
	}

	// Extensions/conversions
	switch op {
	case ir.Oextsb, ir.Oextub, ir.Oextsh, ir.Oextuh, ir.Oextsw, ir.Oextuw,
		ir.Otruncd, ir.Ocast:
		return true
	}

	// Copy
	switch op {
	case ir.Ocopy:
		return true
	}

	// Madd/msub
	switch op {
	case ir.Omadd, ir.Omsub:
		return true
	}

	return false
}
