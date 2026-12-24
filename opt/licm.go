package opt

import (
	analysis "github.com/ugurkorkmaz/qbe-go/analysis"
	ir "github.com/ugurkorkmaz/qbe-go/ir"
)

// LICM performs Loop-Invariant Code Motion, hoisting pure invariant
// instructions from natural loops to their preheaders.
func LICM(f *ir.Function) bool {
	if f.Start == nil {
		return false
	}

	// Fast path: if the CFG has no cycle (is acyclic), there are no natural
	// loops, so LICM has nothing to do. This avoids filling analyses and
	// allocating maps for functions that are already in structured form.
	if !hasCycle(f) {
		return false
	}

	if !analysis.IsSSA(f) {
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

		// Identify movable instructions via fixpoint iteration.
		// No loopInsns snapshot: iterate loopBlocks directly each fixpoint step.

		changed := true
		for changed {
			changed = false
			// Iterate loopBlocks directly; no copying loopInsns.
			for _, blk := range loopBlocks {
				for i := range blk.Ins {
					ins := &blk.Ins[i]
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
		}

		// Count hoisted temps.
		hoistCount := 0
		for _, v := range hoistable {
			if v {
				hoistCount++
			}
		}
		if hoistCount == 0 {
			continue
		}

		// Collect hoistList and remove moved instructions in a single pass
		// over f.Blocks ∩ loopBlockSet using in-place write-index compaction.
		// Also build hoistList in RPO block order (defs before uses).
		var hoistList []ir.Instruction

		// Single pass: for each loop block in RPO order, compact Ins in place
		// and collect hoisted instructions.
		for _, rb := range f.Blocks {
			if !loopBlockSet[rb] {
				continue
			}
			ins := rb.Ins
			w := 0
			for i := range ins {
				if ins[i].To.IsTmp() && hoistable[ins[i].To] {
					hoistList = append(hoistList, ins[i])
					continue
				}
				ins[w] = ins[i]
				w++
			}
			rb.Ins = ins[:w]
		}

		if len(hoistList) == 0 {
			continue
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
			// Append hoistable instructions before the terminator.
			// Use append to add after existing instructions.
			existing := f.Blocks[preheadIdx].Ins
			f.Blocks[preheadIdx].Ins = append(existing, hoistList...)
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
// Allocation-light: uses []uint8 color slice indexed by block ID when IDs are
// dense and valid, falling back to map[*ir.Block]uint8. Iterative DFS avoids
// recursion/closure allocations.
func hasCycle(f *ir.Function) bool {
	nBlk := uint32(len(f.Blocks))

	// Check if block IDs are dense and valid for slice indexing
	useSlice := nBlk > 0 && nBlk <= 4096
	var color []uint8
	if useSlice {
		color = make([]uint8, nBlk)
		// Validate IDs are in range and unique in one pass; reset marks to 0 first
		seen := make([]bool, nBlk)
		idsValid := true
		for _, b := range f.Blocks {
			if b.Id < 0 || b.Id >= nBlk {
				idsValid = false
				break
			}
			if seen[b.Id] {
				idsValid = false
				break
			}
			seen[b.Id] = true
		}
		if !idsValid {
			useSlice = false
		}
		// Ensure all marks start at 0 (white)
		if useSlice && color != nil {
			for i := range color {
				color[i] = 0
			}
		}
	}

	if useSlice && color != nil {
		// Iterative DFS using explicit stack with (block, state):
		// state 0 = enter (mark gray, process S1), 1 = after S1 (process S2), 2 = done (mark black)
		const (
			white = 0
			gray  = 1
			black = 2
		)

		type dfsFrame struct {
			b     *ir.Block
			state int // 0=enter, 1=after S1, 2=done
		}
		stack := []dfsFrame{{b: f.Blocks[0], state: 0}} // will be rebuilt per start

		// Start DFS from each unvisited block
		for _, start := range f.Blocks {
			if color[start.Id] != white {
				continue
			}

			stack = stack[:0]
			stack = append(stack, dfsFrame{b: start, state: 0})

			for len(stack) > 0 {
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]

				b := top.b
				switch top.state {
				case 0:
					// Enter: mark gray
					color[b.Id] = gray
					// Push done state (state 2) so we mark black after successors
					stack = append(stack, dfsFrame{b: b, state: 2})
					// Push S1 processor (state 0)
					if s1 := b.S1; s1 != nil {
						if color[s1.Id] == gray {
							return true // back edge -> cycle
						}
						if color[s1.Id] == white {
							stack = append(stack, dfsFrame{b: s1, state: 0})
						}
					}
				case 1:
					// After S1 processed: now process S2
					if s2 := b.S2; s2 != nil {
						if color[s2.Id] == gray {
							return true // back edge -> cycle
						}
						if color[s2.Id] == white {
							stack = append(stack, dfsFrame{b: s2, state: 0})
						}
					}
				case 2:
					// All successors processed; mark black
					color[b.Id] = black
				}
			}
		}
	} else {
		// Fallback to map-based iterative DFS with explicit stack per start block
		colorMap := make(map[*ir.Block]int) // 0=white, 1=gray, 2=black
		for _, b := range f.Blocks {
			colorMap[b] = 0 // white = 0
		}

		// Iterative DFS with explicit stack per start block
		type stackEntry struct {
			b     *ir.Block
			stage int // 0=enter, 1=after S1, 2=after S2, 3=done
		}
		for _, start := range f.Blocks {
			if colorMap[start] != 0 {
				continue
			}

			stack := []stackEntry{{b: start, stage: 0}}

			for len(stack) > 0 {
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]

				b := top.b
				switch top.stage {
				case 0:
					// Enter: mark gray
					colorMap[b] = 1 // gray
					// Push states: after S1, after S2, done
					stack = append(stack, stackEntry{b: b, stage: 1})
					stack = append(stack, stackEntry{b: b, stage: 2})
					stack = append(stack, stackEntry{b: b, stage: 3})
					// Push S1
					if s1 := b.S1; s1 != nil {
						if colorMap[s1] == 1 {
							return true // back edge -> cycle
						}
						if colorMap[s1] == 0 {
							stack = append(stack, stackEntry{b: s1, stage: 0})
						}
					}
				case 1:
					// After S1: now process S2
					stack = append(stack, stackEntry{b: b, stage: 2})
					stack = append(stack, stackEntry{b: b, stage: 3})
					// Push S2
					if s2 := b.S2; s2 != nil {
						if colorMap[s2] == 1 {
							return true // back edge -> cycle
						}
						if colorMap[s2] == 0 {
							stack = append(stack, stackEntry{b: s2, stage: 0})
						}
					}
				case 2:
					// after S2
					stack = append(stack, stackEntry{b: b, stage: 3})
					// Push S2 again... actually let's simplify
					_ = b
				case 3:
					// All successors processed; mark black
					colorMap[b] = 2 // black
				}
			}
		}
	}
	return false
}
