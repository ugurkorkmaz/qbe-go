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

	// Fast path: if the CFG has no cycle (is acyclic), there are no natural
	// loops, so LICM has nothing to do. This avoids filling analyses and
	// allocating maps for functions that are already in structured form.
	if !hasCycle(f) {
		return false
	}

	// Recompute CFG analyses
	analysis.FillPreds(f)
	analysis.FillRPO(f)
	analysis.FillDom(f)

	// Find natural loops via back edges: for each block b, for each successor s
	// where s != nil && analysis.IsDom(s, b), that edge b->s is a back edge and s
	// is the loop header. Collect back-edge tails per header.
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

	// Build uniqueHeaders in deterministic RPO order instead of random map
	// iteration. f.Blocks is already in RPO order after FillRPO.
	uniqueHeaders := []*ir.Block{}
	seenH := make(map[*ir.Block]bool)
	for _, h := range f.Blocks {
		if _, exists := loopEntries[h]; exists {
			if !seenH[h] {
				seenH[h] = true
				uniqueHeaders = append(uniqueHeaders, h)
			}
		}
	}

	movedAny := false

	for _, header := range uniqueHeaders {
		// Build the natural loop body: header + all blocks reachable from
		// tails via reverse CFG predecessor traversal, stopping at the header.
		loopBlocks := collectNaturalLoop(header, loopEntries[header], f)

		// Build a set for O(1) membership test instead of nested linear scans
		loopBlockSet := make(map[*ir.Block]bool)
		for _, blk := range loopBlocks {
			loopBlockSet[blk] = true
		}

		// Find the preheader: the header must have exactly one predecessor
		// outside the loop, and that predecessor must have
		// Jmp.Type == ir.Jjmp, S1 == header, S2 == nil, and is not the
		// header itself. Otherwise skip that loop.
		preheader := findPreheader(f, header, loopBlockSet)
		if preheader == nil {
			continue
		}

		// Identify movable instructions via fixpoint iteration.
		// An instruction is hoistable if:
		//   1. Its opcode is a pure non-trapping scalar op
		//   2. Every RTmp operand is defined outside the loop OR by another
		//      instruction already marked hoistable in this loop (fixpoint)
		//   3. Destination is RTmp
		//   4. No HasSideEffects()
		hoistable := make(map[ir.Ref]bool) // temp -> is hoistable

		// Single snapshot of loop instructions built once before fixpoint loop
		var loopInsns []ir.Instruction
		for _, blk := range loopBlocks {
			loopInsns = append(loopInsns, blk.Ins...)
		}

		// Build inLoopDef: temps defined inside the loop body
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

		changed := true
		for changed {
			changed = false
			// Iterate over the pre-built snapshot; fixpoint just marks temps
			// in hoistable until no new temps are added.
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
		// before we remove them from original blocks.
		type hoistedIns struct {
			ins   ir.Instruction
			block *ir.Block
			index int
		}
		var toHoist []hoistedIns

		for _, blk := range loopBlocks {
			for i, ins := range blk.Ins {
				if hoistable[ins.To] {
					toHoist = append(toHoist, hoistedIns{ins: ins, block: blk, index: i})
				}
			}
		}

		if len(toHoist) == 0 {
			continue
		}

		// Collect hoisted instructions in valid order BEFORE removing them from
		// original blocks. Iterate f.Blocks (RPO order) restricted to the loop
		// block set, in original per-block instruction order.
		var hoistList []ir.Instruction
		seenLoopBlk := make(map[*ir.Block]bool)
		for _, blk := range loopBlocks {
			seenLoopBlk[blk] = true
		}
		hoistedTemps := make(map[ir.Ref]bool)
		for _, h := range toHoist {
			hoistedTemps[h.ins.To] = true
			hoistList = append(hoistList, h.ins)
		}

		// Remove moved instructions from their original blocks in a single
		// rebuild pass. Group by block, collect indices to remove, rebuild each
		// block's Ins slice once (filtering out moved indices).
		indicesPerBlock := make(map[*ir.Block][]int)
		for _, h := range toHoist {
			indicesPerBlock[h.block] = append(indicesPerBlock[h.block], h.index)
		}

		for b, idxList := range indicesPerBlock {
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

		movedAny = true
	}

	// FillUse once at the very end of LICM, only if at least one instruction was moved
	if movedAny {
		analysis.FillUse(f)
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
func findPreheader(f *ir.Function, header *ir.Block, loopBlockSet map[*ir.Block]bool) *ir.Block {
	// Count predecessors of header that are outside the loop
	outsidePreds := 0
	var outsidePred *ir.Block
	for _, p := range header.Pred {
		if !loopBlockSet[p] {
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

// hasCycle detects whether the function's CFG has any cycle using DFS with
// 3-state marks (white/gray/black) over blocks reachable via S1/S2 edges.
// If the CFG is acyclic, LICM has no natural loops to operate on.
func hasCycle(f *ir.Function) bool {
	// 0 = white (unvisited), 1 = gray (in progress), 2 = black (done)
	const white = 0
	const gray = 1
	const black = 2

	color := make(map[*ir.Block]int)
	for _, b := range f.Blocks {
		color[b] = white
	}

	var dfs func(b *ir.Block) bool
	dfs = func(b *ir.Block) bool {
		color[b] = gray
		// Check both successors
		for _, s := range []*ir.Block{b.S1, b.S2} {
			if s == nil {
				continue
			}
			if color[s] == gray {
				return true // found a back edge -> cycle
			}
			if color[s] == white {
				if dfs(s) {
					return true
				}
			}
		}
		color[b] = black
		return false
	}

	// Start DFS from each unvisited block
	for _, b := range f.Blocks {
		if color[b] == white {
			if dfs(b) {
				return true
			}
		}
	}
	return false
}