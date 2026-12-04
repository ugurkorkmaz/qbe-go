package codegen

import (
	"math/bits"
	"sort"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/ir"
	"github.com/ugurkorkmaz/qbe-go/util"
)

// Physical register-file masks. Register IDs below 32 are GPRs; V0 starts at
// 32, so the upper half of a uint64 names FPRs.
const (
	gprFileMask uint64 = 1<<32 - 1
	fprFileMask uint64 = ^gprFileMask

	// On AAPCS64 the first 19 GPRs and the caller-saved FPRs may be clobbered
	// by a call or a TLS address lookup.
	callerSavedMask uint64 = (1<<19 - 1) | (0xff << 32) | (0xffff << 48)

	// A call uses its argument registers implicitly. ABI lowering writes them
	// with copies, so the register allocator must keep those physical values
	// live until the call even though the call instruction has no explicit
	// register operands.
	callArgMask uint64 = (1<<10 - 1) | (0xff << 32)
)

var (
	gprAllocOrder = []int{
		8, 9, 10, 11, 12, 13,
		0, 1, 2, 3, 4, 5, 6, 7,
		19, 20, 21, 22, 23, 24, 25, 26, 27, 28,
	}
	fprAllocOrder = []int{
		48, 49, 50, 51, 52, 53, 54, 55, 56, 57, 58, 59, 60, 61,
		32, 33, 34, 35, 36, 37, 38, 39,
		40, 41, 42, 43, 44, 45, 46, 47,
	}
	gprAllowedMask = refsMask(gprAllocOrder)
	fprAllowedMask = refsMask(fprAllocOrder)
	gprCalleeMask  = uint64(((1 << 10) - 1) << 19)
	fprCalleeMask  = uint64(((1 << 8) - 1) << 40)
)

// graphAllocator assigns registers with a global interference graph. Unlike a
// block-local backward scan, a value has one color for its entire live range.
// Copy-related values are coalesced before coloring when their live ranges do
// not interfere, which removes the parallel-copy and ABI move chains that a
// local allocator has to shade with extra registers.
type graphAllocator struct {
	f         *ir.Function
	n         uint32
	adj       []util.BitSet // temp-temp interference
	forbidden []uint64      // physical registers live at the same time
	global    []bool        // value survives a call or TLS lookup
	prefer    []int         // preferred physical color, usually a copy peer
}

// graphGroup is one coalesced coloring node.
type graphGroup struct {
	temps     []uint32
	cls       ir.Class
	forbidden uint64
	global    bool
	prefer    int
}

// allocateGraph runs the global allocator. It returns false without changing
// the IR if the graph cannot be colored; Allocate treats that as an invariant
// violation.
func (ra *RegAllocator) allocateGraph() bool {
	if ra.F.NTmp == 0 {
		return true
	}

	// Store and blit instructions use the zero Ref for "no result". Temp 0 is
	// a reserved placeholder, so normalize it before it is mistaken for a
	// real definition by interference or callee-save scanning.
	for _, b := range ra.F.Blocks {
		for i := range b.Ins {
			ins := &b.Ins[i]
			if ins.To.IsTmp() && ins.To.Val == 0 {
				ins.To = ir.Undef
			}
		}
	}

	// ABI lowering has already run, but recomputing keeps this pass usable
	// from direct codegen tests as well.
	analysis.Liveness(ra.F)

	ga := &graphAllocator{
		f:         ra.F,
		n:         ra.F.NTmp,
		forbidden: make([]uint64, ra.F.NTmp),
		global:    make([]bool, ra.F.NTmp),
		prefer:    make([]int, ra.F.NTmp),
	}
	for i := range ga.prefer {
		ga.prefer[i] = -1
	}

	ga.computePhysicalLiveness()
	ga.buildInterference()
	pairs := ga.noteCopies()

	// First try full move coalescing. If that over-constrains the graph rather
	// than exposing another free color, retry with independent copy nodes.
	if ga.colorAndRewrite(pairs, true) {
		return true
	}
	if ga.colorAndRewrite(pairs, false) {
		return true
	}
	return false
}

func refsMask(regs []int) uint64 {
	var mask uint64
	for _, r := range regs {
		if r >= 0 && r < 64 {
			mask |= uint64(1) << uint(r)
		}
	}
	return mask
}

func regBit(r int) uint64 {
	if r < 0 || r >= 64 {
		return 0
	}
	return uint64(1) << uint(r)
}

func isCalleeSavedReg(r int) bool {
	return (r >= 19 && r <= 28) || (r >= 40 && r <= 47)
}

// computePhysicalLiveness finds where fixed ABI registers are live and records
// a conflict with every temporary whose live range overlaps them. Modeled as a
// normal variable-level liveness problem, a physical register may have several
// disjoint live ranges, which is important for reusing x0..x7 after their
// incoming argument copies have run.
func (ga *graphAllocator) computePhysicalLiveness() {
	blocks := ga.f.Blocks
	index := make(map[*ir.Block]int, len(blocks))
	for i, b := range blocks {
		index[b] = i
	}

	gen := make([]uint64, len(blocks))
	kill := make([]uint64, len(blocks))
	for i, b := range blocks {
		gen[i], kill[i] = physicalBlockSets(b)
	}

	physIn := make([]uint64, len(blocks))
	physOut := make([]uint64, len(blocks))
	changed := true
	for changed {
		changed = false
		for i := len(blocks) - 1; i >= 0; i-- {
			b := blocks[i]
			var out uint64
			if b.S1 != nil {
				out |= physIn[index[b.S1]]
			}
			if b.S2 != nil {
				out |= physIn[index[b.S2]]
			}
			if out != physOut[i] {
				physOut[i] = out
				changed = true
			}
			in := gen[i] | (out &^ kill[i])
			if in != physIn[i] {
				physIn[i] = in
				changed = true
			}
		}
	}

	for bi, b := range blocks {
		live := util.NewBitSet(ga.n)
		live.Copy(b.Out)
		if b.Jmp.Arg.IsTmp() {
			live.Set(b.Jmp.Arg.Val)
		}

		physLive := physOut[bi]
		if b.Jmp.Arg.Kind == ir.RReg {
			physLive |= regBit(int(b.Jmp.Arg.Val))
		}
		ga.notePhysicalConflict(&live, physLive)

		for j := len(b.Ins) - 1; j >= 0; j-- {
			ins := &b.Ins[j]

			if ins.Op == ir.Ocall || ins.Op == ir.Otlsaddr {
				for t := uint32(0); t < ga.n; t++ {
					if !live.Has(t) {
						continue
					}
					if ins.To.IsTmp() && ins.To.Val == t {
						continue
					}
					ga.global[t] = true
				}
			}

			// Convert live-after to live-before. Reads happen before writes,
			// so call clobbers are removed before argument registers are
			// added back as uses.
			if ins.Op == ir.Ocall || ins.Op == ir.Otlsaddr {
				physLive &^= callerSavedMask
			}
			if ins.To.Kind == ir.RReg {
				physLive &^= regBit(int(ins.To.Val))
			}
			for _, arg := range ins.Arg {
				if arg.Kind == ir.RReg {
					physLive |= regBit(int(arg.Val))
				}
			}
			if ins.Op == ir.Ocall {
				physLive |= callArgMask
			}

			if ins.To.IsTmp() {
				live.Clear(ins.To.Val)
			}
			for _, arg := range ins.Arg {
				if arg.IsTmp() {
					live.Set(arg.Val)
				}
			}

			ga.notePhysicalConflict(&live, physLive)
		}
	}
}

// physicalBlockSets computes the usual Gen/Kill sets for ABI registers. A
// call or TLS lookup kills every caller-saved register after its arguments are
// read.
func physicalBlockSets(b *ir.Block) (gen, kill uint64) {
	noteUse := func(r ir.Ref) {
		if r.Kind != ir.RReg {
			return
		}
		bit := regBit(int(r.Val))
		if kill&bit == 0 {
			gen |= bit
		}
	}
	noteDef := func(r ir.Ref) {
		if r.Kind == ir.RReg {
			kill |= regBit(int(r.Val))
		}
	}

	for i := range b.Ins {
		ins := &b.Ins[i]
		for _, arg := range ins.Arg {
			noteUse(arg)
		}
		noteDef(ins.To)
		if ins.Op == ir.Ocall {
			// Arguments are read before the call clobbers caller-saved
			// registers.
			for r := 0; r < 64; r++ {
				if callArgMask&regBit(r) != 0 {
					noteUse(ir.PhysicalReg(r))
				}
			}
			kill |= callerSavedMask
		} else if ins.Op == ir.Otlsaddr {
			kill |= callerSavedMask
		}
	}
	noteUse(b.Jmp.Arg)
	return gen, kill
}

func (ga *graphAllocator) notePhysicalConflict(live *util.BitSet, physLive uint64) {
	if physLive == 0 {
		return
	}
	for t := uint32(0); t < ga.n; t++ {
		if !live.Has(t) {
			continue
		}
		if ga.f.Temps[t].Cls.IsFloat() {
			ga.forbidden[t] |= physLive & fprFileMask
		} else {
			ga.forbidden[t] |= physLive & gprFileMask
		}
	}
}

// buildInterference builds the temp interference graph. A result conflicts
// with the values live after its definition; block entry and exit cliques
// cover values that are live together without an internal definition.
func (ga *graphAllocator) buildInterference() {
	ga.adj = make([]util.BitSet, ga.n)
	for i := range ga.adj {
		ga.adj[i] = util.NewBitSet(ga.n)
	}

	for _, b := range ga.f.Blocks {
		live := util.NewBitSet(ga.n)
		live.Copy(b.Out)
		if b.Jmp.Arg.IsTmp() {
			live.Set(b.Jmp.Arg.Val)
		}
		ga.addClique(&live)

		for j := len(b.Ins) - 1; j >= 0; j-- {
			ins := &b.Ins[j]
			if ins.To.IsTmp() {
				tid := ins.To.Val
				eachBit(live, func(other uint32) {
					if other != tid {
						ga.addEdge(tid, other)
					}
				})
				live.Clear(tid)
			}
			for _, arg := range ins.Arg {
				if arg.IsTmp() {
					live.Set(arg.Val)
				}
			}
		}
		ga.addClique(&live)
	}
}

func (ga *graphAllocator) addEdge(a, b uint32) {
	if a == b {
		return
	}
	ga.adj[a].Set(b)
	ga.adj[b].Set(a)
}

func (ga *graphAllocator) addClique(live *util.BitSet) {
	ids := make([]uint32, 0, live.Count())
	eachBit(*live, func(t uint32) {
		ids = append(ids, t)
	})
	for i := 0; i < len(ids); i++ {
		for j := i + 1; j < len(ids); j++ {
			ga.addEdge(ids[i], ids[j])
		}
	}
}

func eachBit(s util.BitSet, fn func(uint32)) {
	for wi, word := range s.Words {
		for word != 0 {
			bit := bits.TrailingZeros64(word)
			idx := uint32(wi*64 + bit)
			if idx < s.Size {
				fn(idx)
			}
			word &^= uint64(1) << uint(bit)
		}
	}
}

// noteCopies records copy preferences and returns temp-temp copy pairs that
// are candidates for coalescing.
func (ga *graphAllocator) noteCopies() [][2]uint32 {
	var pairs [][2]uint32
	for _, b := range ga.f.Blocks {
		for i := range b.Ins {
			ins := &b.Ins[i]
			if ins.Op != ir.Ocopy {
				continue
			}
			switch {
			case ins.To.IsTmp() && ins.Arg[0].IsTmp():
				if ins.To.Val != ins.Arg[0].Val {
					pairs = append(pairs, [2]uint32{ins.To.Val, ins.Arg[0].Val})
				}
			case ins.To.IsTmp() && ins.Arg[0].Kind == ir.RReg:
				ga.setPrefer(ins.To.Val, int(ins.Arg[0].Val))
			case ins.To.Kind == ir.RReg && ins.Arg[0].IsTmp():
				ga.setPrefer(ins.Arg[0].Val, int(ins.To.Val))
			}
		}
	}
	return pairs
}

func (ga *graphAllocator) setPrefer(t uint32, reg int) {
	if ga.prefer[t] == -1 {
		ga.prefer[t] = reg
	}
}

// colorAndRewrite builds coalescing groups, colors them, and only then mutates
// the IR. A failed attempt is side-effect free.
func (ga *graphAllocator) colorAndRewrite(pairs [][2]uint32, coalesce bool) bool {
	groups, tempGroup, groupAdj := ga.buildGroups(pairs, coalesce)
	if len(groups) == 0 {
		return true
	}
	colors, ok := ga.colorGroups(groups, groupAdj)
	if !ok {
		return false
	}

	tempColor := make([]int, ga.n)
	for t := uint32(0); t < ga.n; t++ {
		tempColor[t] = colors[tempGroup[t]]
	}
	ga.rewrite(tempColor)
	ga.recordCalleeSaved()
	return true
}

func (ga *graphAllocator) buildGroups(pairs [][2]uint32, coalesce bool) ([]graphGroup, []int, []util.BitSet) {
	uf := make([]uint32, ga.n)
	members := make([][]uint32, ga.n)
	for i := uint32(0); i < ga.n; i++ {
		uf[i] = i
	}
	var find func(uint32) uint32
	find = func(x uint32) uint32 {
		if uf[x] != x {
			uf[x] = find(uf[x])
		}
		return uf[x]
	}

	if coalesce {
		for _, pair := range pairs {
			ra, rb := find(pair[0]), find(pair[1])
			if ra == rb {
				continue
			}
			if ga.f.Temps[ra].Cls != ga.f.Temps[rb].Cls {
				continue
			}
			ma, mb := members[ra], members[rb]
			if ma == nil {
				ma = []uint32{ra}
			}
			if mb == nil {
				mb = []uint32{rb}
			}
			if ga.groupsInterfere(ma, mb) {
				continue
			}

			// Keep union-find balanced so subsequent interference checks
			// scan the smaller side.
			if len(ma) < len(mb) {
				ra, rb = rb, ra
				ma, mb = mb, ma
			}
			uf[rb] = ra
			members[ra] = append(ma, mb...)
			members[rb] = nil
		}
	}

	groupIndex := make(map[uint32]int)
	tempGroup := make([]int, ga.n)
	var groups []graphGroup
	for t := uint32(0); t < ga.n; t++ {
		root := find(t)
		idx, ok := groupIndex[root]
		if !ok {
			idx = len(groups)
			groupIndex[root] = idx
			groups = append(groups, graphGroup{
				cls:    ga.f.Temps[t].Cls,
				prefer: -1,
			})
		}
		groups[idx].temps = append(groups[idx].temps, t)
		groups[idx].forbidden |= ga.forbidden[t]
		groups[idx].global = groups[idx].global || ga.global[t]
		if groups[idx].prefer == -1 && ga.prefer[t] >= 0 {
			groups[idx].prefer = ga.prefer[t]
		}
		tempGroup[t] = idx
	}

	groupAdj := make([]util.BitSet, len(groups))
	for i := range groupAdj {
		groupAdj[i] = util.NewBitSet(uint32(len(groups)))
	}
	for t := uint32(0); t < ga.n; t++ {
		src := tempGroup[t]
		eachBit(ga.adj[t], func(other uint32) {
			dst := tempGroup[other]
			if src != dst {
				groupAdj[src].Set(uint32(dst))
				groupAdj[dst].Set(uint32(src))
			}
		})
	}
	return groups, tempGroup, groupAdj
}

func (ga *graphAllocator) groupsInterfere(a, b []uint32) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	inB := make(map[uint32]bool, len(b))
	for _, t := range b {
		inB[t] = true
	}
	for _, t := range a {
		conflict := false
		eachBit(ga.adj[t], func(other uint32) {
			if inB[other] {
				conflict = true
			}
		})
		if conflict {
			return true
		}
	}
	return false
}

func (ga *graphAllocator) colorGroups(groups []graphGroup, groupAdj []util.BitSet) ([]int, bool) {
	ng := len(groups)
	masks := make([]uint64, ng)
	for i := range groups {
		mask := gprAllowedMask
		if groups[i].cls.IsFloat() {
			mask = fprAllowedMask
		}
		if groups[i].global {
			if groups[i].cls.IsFloat() {
				mask &= fprCalleeMask
			} else {
				mask &= gprCalleeMask
			}
		}
		mask &^= groups[i].forbidden
		if mask == 0 {
			return nil, false
		}
		masks[i] = mask
	}

	// Convert the group interference bitsets to adjacency lists for fast
	// saturation updates.
	neighbors := make([][]int, ng)
	for i := range groups {
		eachBit(groupAdj[i], func(j uint32) {
			neighbors[i] = append(neighbors[i], int(j))
		})
	}

	colors := make([]int, ng)
	for i := range colors {
		colors[i] = -1
	}
	used := make([]uint64, ng)
	remaining := ng

	for remaining > 0 {
		best := -1
		bestSat := -1
		bestAvail := 65
		bestDegree := -1
		for i := 0; i < ng; i++ {
			if colors[i] != -1 {
				continue
			}
			avail := masks[i] &^ used[i]
			if avail == 0 {
				return nil, false
			}
			sat := bits.OnesCount64(used[i])
			availCount := bits.OnesCount64(avail)
			degree := len(neighbors[i])
			if best == -1 ||
				sat > bestSat ||
				(sat == bestSat && availCount < bestAvail) ||
				(sat == bestSat && availCount == bestAvail && degree > bestDegree) {
				best = i
				bestSat = sat
				bestAvail = availCount
				bestDegree = degree
			}
		}
		if best == -1 {
			return nil, false
		}

		avail := masks[best] &^ used[best]
		chosen := -1
		if p := groups[best].prefer; p >= 0 && avail&regBit(p) != 0 {
			chosen = p
		}
		if chosen == -1 {
			order := gprAllocOrder
			if groups[best].cls.IsFloat() {
				order = fprAllocOrder
			}
			for _, r := range order {
				if avail&regBit(r) != 0 {
					chosen = r
					break
				}
			}
		}
		if chosen == -1 {
			return nil, false
		}

		colors[best] = chosen
		for _, nb := range neighbors[best] {
			used[nb] |= regBit(chosen)
		}
		remaining--
	}
	return colors, true
}

func (ga *graphAllocator) rewrite(tempColor []int) {
	for _, b := range ga.f.Blocks {
		newIns := make([]ir.Instruction, 0, len(b.Ins))
		for i := range b.Ins {
			ins := b.Ins[i]
			if ins.To.IsTmp() {
				ins.To = ir.PhysicalReg(tempColor[ins.To.Val])
			}
			for n := 0; n < len(ins.Arg); n++ {
				if ins.Arg[n].IsTmp() {
					ins.Arg[n] = ir.PhysicalReg(tempColor[ins.Arg[n].Val])
				}
			}
			if ins.Op == ir.Ocopy && ins.To.Kind == ir.RReg && ins.Arg[0].Kind == ir.RReg && ins.To.Val == ins.Arg[0].Val {
				continue
			}
			newIns = append(newIns, ins)
		}
		b.Ins = newIns
		if b.Jmp.Arg.IsTmp() {
			b.Jmp.Arg = ir.PhysicalReg(tempColor[b.Jmp.Arg.Val])
		}
	}
}

func (ga *graphAllocator) recordCalleeSaved() {
	saved := make(map[int]bool)
	note := func(r ir.Ref) {
		if r.Kind == ir.RReg && isCalleeSavedReg(int(r.Val)) {
			saved[int(r.Val)] = true
		}
	}
	for _, b := range ga.f.Blocks {
		for i := range b.Ins {
			ins := &b.Ins[i]
			note(ins.To)
			for _, arg := range ins.Arg {
				note(arg)
			}
		}
		note(b.Jmp.Arg)
	}

	ga.f.CalleeSaved = ga.f.CalleeSaved[:0]
	for r := range saved {
		ga.f.CalleeSaved = append(ga.f.CalleeSaved, r)
	}
	sort.Ints(ga.f.CalleeSaved)
}
