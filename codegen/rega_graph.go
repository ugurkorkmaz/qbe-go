package codegen

import (
	"math/bits"
	"sort"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/arch"
	"github.com/ugurkorkmaz/qbe-go/ir"
	"github.com/ugurkorkmaz/qbe-go/util"
)

// graphAllocator assigns registers with a global interference graph. Unlike a
// block-local backward scan, a value has one color for its entire live range.
// Copy-related values are coalesced before coloring when their live ranges do
// not interfere, which removes the parallel-copy and ABI move chains that a
// local allocator has to shade with extra registers.
type graphAllocator struct {
	f         *ir.Function
	n         uint32
	adj       []util.BitSet // temp-temp interference, indexed by dense node
	forbidden []uint64      // physical registers live at the same time
	global    []bool        // value survives a call or TLS lookup
	prefer    []int         // preferred physical color, usually a copy peer
	present   []bool        // temp appears in the IR, not a reserved placeholder
	regs      arch.RegConfig
	nodeOf    []int32  // temp ID -> dense graph node, or -1
	nodeTmp   []uint32 // dense graph node -> temp ID
}

// graphGroup is one coalesced coloring node. Membership is tracked separately
// as tempGroup, so the node itself only carries coloring attributes.
type graphGroup struct {
	cls       ir.Class
	forbidden uint64
	global    bool
	prefer    int
}

// allocateGraph runs the global allocator. It returns false without changing
// the IR if the graph cannot be colored; Allocate treats that as an invariant
// violation.
func (ra *RegAllocator) allocateGraph() (bool, []uint32) {
	if ra.F.NTmp == 0 {
		return true, nil
	}
	// Spilling and ABI lowering can add instructions after the last liveness
	// pass. Recompute block live sets before building the interference graph.
	analysis.Liveness(ra.F)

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

	ga := &graphAllocator{
		f:         ra.F,
		n:         ra.F.NTmp,
		forbidden: make([]uint64, ra.F.NTmp),
		global:    make([]bool, ra.F.NTmp),
		prefer:    make([]int, ra.F.NTmp),
		present:   make([]bool, ra.F.NTmp),
		regs:      ra.Target.Registers(),
	}
	for i := range ga.prefer {
		ga.prefer[i] = -1
	}

	ga.computePhysicalLiveness()
	ga.markPresent()
	ga.buildInterference()
	pairs := ga.noteCopies()

	// First try full move coalescing. If that over-constrains the graph rather
	// than exposing another free color, retry with independent copy nodes.
	if ok, _ := ga.colorAndRewrite(pairs, true); ok {
		return true, nil
	}
	if ok, spill := ga.colorAndRewrite(pairs, false); ok {
		return true, nil
	} else {
		return false, spill
	}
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
		gen[i], kill[i] = physicalBlockSets(b, ga.regs)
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

	live := util.NewBitSet(ga.n)
	for bi, b := range blocks {
		live.Reset()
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

			// A physical register's value after a definition overlaps
			// every temporary that is live after the instruction. Record
			// that conflict before converting the physical set to
			// live-before for uses.
			ga.notePhysicalConflict(&live, physLive)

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
				physLive &^= ga.regs.CallerSaved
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
				physLive |= ga.regs.CallArgs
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
func physicalBlockSets(b *ir.Block, regs arch.RegConfig) (gen, kill uint64) {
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
				if regs.CallArgs&regBit(r) != 0 {
					noteUse(ir.PhysicalReg(r))
				}
			}
			kill |= regs.CallerSaved
		} else if ins.Op == ir.Otlsaddr {
			kill |= regs.CallerSaved
		}
	}
	noteUse(b.Jmp.Arg)
	return gen, kill
}

func (ga *graphAllocator) notePhysicalConflict(live *util.BitSet, physLive uint64) {
	if physLive == 0 {
		return
	}
	gprPhys := physLive & ga.regs.GPRMask
	fprPhys := physLive & ga.regs.FPRMask
	for wi, word := range live.Words {
		for word != 0 {
			bit := bits.TrailingZeros64(word)
			t := uint32(wi*64 + bit)
			if t < ga.n {
				if ga.f.Temps[t].Cls.IsFloat() {
					ga.forbidden[t] |= fprPhys
				} else {
					ga.forbidden[t] |= gprPhys
				}
			}
			word &^= uint64(1) << uint(bit)
		}
	}
}

// markPresent assigns dense graph-node numbers to temporaries that actually
// occur in the IR. The builder reserves the first 64 temp IDs, and later
// passes leave gaps, so allocating interference rows for every ID is wasteful.
func (ga *graphAllocator) markPresent() {
	mark := func(r ir.Ref) {
		if r.IsTmp() && r.Val < ga.n {
			ga.present[r.Val] = true
		}
	}
	for _, b := range ga.f.Blocks {
		mark(b.Jmp.Arg)
		for i := range b.Ins {
			mark(b.Ins[i].To)
			for _, arg := range b.Ins[i].Arg {
				mark(arg)
			}
		}
	}
	ga.nodeOf = make([]int32, ga.n)
	for i := range ga.nodeOf {
		ga.nodeOf[i] = -1
	}
	ga.nodeTmp = make([]uint32, 0, ga.n)
	for t := uint32(0); t < ga.n; t++ {
		if ga.present[t] {
			ga.nodeOf[t] = int32(len(ga.nodeTmp))
			ga.nodeTmp = append(ga.nodeTmp, t)
		}
	}
}

// buildInterference builds the temp interference graph. A result conflicts
// with the values live after its definition; block entry and exit cliques
// cover values that are live together without an internal definition.
func (ga *graphAllocator) buildInterference() {
	n := uint32(len(ga.nodeTmp))
	words := int((n + 63) / 64)
	backing := make([]uint64, int(n)*words)
	ga.adj = make([]util.BitSet, n)
	for i := range ga.adj {
		ga.adj[i] = util.BitSet{
			Words: backing[i*words : (i+1)*words],
			Size:  n,
		}
	}

	live := util.NewBitSet(ga.n)
	for _, b := range ga.f.Blocks {
		live.Reset()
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
	na, nb := ga.nodeOf[a], ga.nodeOf[b]
	if na < 0 || nb < 0 || na == nb {
		return
	}
	ga.adj[na].Set(uint32(nb))
	ga.adj[nb].Set(uint32(na))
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
func (ga *graphAllocator) colorAndRewrite(pairs [][2]uint32, coalesce bool) (bool, []uint32) {
	groups, tempGroup, groupAdj, adjWords := ga.buildGroups(pairs, coalesce)
	if len(groups) == 0 {
		return true, nil
	}
	colors, ok, badGroup := ga.colorGroups(groups, groupAdj, adjWords)
	if !ok {
		var spill []uint32
		if badGroup >= 0 {
			// Spill the uncolorable group and its adjacent groups. The
			// failing group is often a short-lived reload; spilling only it
			// would replace it with another reload while leaving the
			// surrounding clique intact.
			targets := map[int]bool{badGroup: true}
			for wi, word := range groupAdj[badGroup*adjWords : (badGroup+1)*adjWords] {
				for word != 0 {
					bit := bits.TrailingZeros64(word)
					nb := wi*64 + bit
					if nb < len(groups) {
						targets[nb] = true
					}
					word &^= uint64(1) << uint(bit)
				}
			}
			for t := uint32(0); t < ga.n; t++ {
				if ga.present[t] && targets[tempGroup[t]] {
					spill = append(spill, t)
				}
			}
		}
		return false, spill
	}

	tempColor := make([]int, ga.n)
	for t := uint32(0); t < ga.n; t++ {
		if ga.present[t] {
			tempColor[t] = colors[tempGroup[t]]
		}
	}
	ga.rewrite(tempColor)
	ga.recordCalleeSaved()
	return true, nil
}

func (ga *graphAllocator) buildGroups(pairs [][2]uint32, coalesce bool) ([]graphGroup, []int, []uint64, int) {
	n := uint32(len(ga.nodeTmp))
	uf := make([]uint32, n)
	next := make([]uint32, n)
	tail := make([]uint32, n)
	size := make([]uint32, n)
	for i := uint32(0); i < n; i++ {
		uf[i] = i
		next[i] = i
		tail[i] = i
		size[i] = 1
	}
	find := func(x uint32) uint32 {
		for uf[x] != x {
			uf[x] = uf[uf[x]]
			x = uf[x]
		}
		return x
	}

	if coalesce && len(pairs) > 0 {
		// mark holds one group's members while checking interference against
		// the other group. A stamp avoids clearing the scratch array.
		mark := make([]uint32, n)
		var stamp uint32
		for _, pair := range pairs {
			na, nb := ga.nodeOf[pair[0]], ga.nodeOf[pair[1]]
			if na < 0 || nb < 0 {
				continue
			}
			ra, rb := find(uint32(na)), find(uint32(nb))
			if ra == rb || ga.f.Temps[ga.nodeTmp[ra]].Cls != ga.f.Temps[ga.nodeTmp[rb]].Cls {
				continue
			}

			// Attach the smaller group to the larger one, keeping ra as the
			// root on ties, and check the smaller group against the larger.
			small, large := rb, ra
			if size[ra] < size[rb] {
				small, large = ra, rb
			}
			stamp++
			for u := large; ; u = next[u] {
				mark[u] = stamp
				if u == tail[large] {
					break
				}
			}
			conflict := false
			for u := small; ; u = next[u] {
				eachBit(ga.adj[u], func(other uint32) {
					if mark[other] == stamp {
						conflict = true
					}
				})
				if u == tail[small] {
					break
				}
			}
			if conflict {
				continue
			}

			uf[small] = large
			next[tail[large]] = small
			tail[large] = tail[small]
			size[large] += size[small]
		}
	}

	groupCount := 0
	for u := uint32(0); u < n; u++ {
		if find(u) == u {
			groupCount++
		}
	}
	// Group indexes follow the lowest temporary in each group, matching the
	// old map-based construction order.
	groups := make([]graphGroup, 0, groupCount)
	for i := range size {
		size[i] = ^uint32(0)
	}
	tempGroup := make([]int, ga.n)
	for i := range tempGroup {
		tempGroup[i] = -1
	}
	for t := uint32(0); t < ga.n; t++ {
		if !ga.present[t] {
			continue
		}
		root := find(uint32(ga.nodeOf[t]))
		if size[root] == ^uint32(0) {
			size[root] = uint32(len(groups))
			groups = append(groups, graphGroup{cls: ga.f.Temps[t].Cls, prefer: -1})
		}
		idx := int(size[root])
		tempGroup[t] = idx
		g := &groups[idx]
		g.forbidden |= ga.forbidden[t]
		g.global = g.global || ga.global[t]
		if g.prefer == -1 && ga.prefer[t] >= 0 {
			g.prefer = ga.prefer[t]
		}
	}

	// Store group adjacency in one flat word matrix to avoid a heap object
	// per group. colorGroups only needs the rows for saturation updates.
	adjWords := (len(groups) + 63) / 64
	groupAdj := make([]uint64, len(groups)*adjWords)
	for t := uint32(0); t < ga.n; t++ {
		if !ga.present[t] {
			continue
		}
		src := tempGroup[t]
		eachBit(ga.adj[ga.nodeOf[t]], func(other uint32) {
			dst := tempGroup[ga.nodeTmp[other]]
			if src != dst {
				groupAdj[src*adjWords+dst/64] |= uint64(1) << (dst % 64)
				groupAdj[dst*adjWords+src/64] |= uint64(1) << (src % 64)
			}
		})
	}
	return groups, tempGroup, groupAdj, adjWords
}

func (ga *graphAllocator) colorGroups(groups []graphGroup, groupAdj []uint64, adjWords int) ([]int, bool, int) {
	ng := len(groups)
	gprAllowed := refsMask(ga.regs.GPRAllocOrder)
	fprAllowed := refsMask(ga.regs.FPRAllocOrder)
	masks := make([]uint64, ng)
	degrees := make([]int, ng)
	for i := range groups {
		mask := gprAllowed
		if groups[i].cls.IsFloat() {
			mask = fprAllowed
		}
		if groups[i].global {
			mask &= ga.regs.CalleeSaved
		}
		mask &^= groups[i].forbidden
		if mask == 0 {
			return nil, false, i
		}
		masks[i] = mask
		degree := 0
		for _, word := range groupAdj[i*adjWords : (i+1)*adjWords] {
			degree += bits.OnesCount64(word)
		}
		degrees[i] = degree
	}

	colors := make([]int, ng)
	for i := range colors {
		colors[i] = -1
	}
	used := make([]uint64, ng)
	sat := make([]uint8, ng)
	availCount := make([]uint8, ng)
	for i := range groups {
		availCount[i] = uint8(bits.OnesCount64(masks[i]))
	}
	active := make([]int, ng)
	for i := range active {
		active[i] = i
	}

	for len(active) > 0 {
		bestPos := -1
		best := -1
		bestSat := -1
		bestAvail := 65
		bestDegree := -1
		for pos, i := range active {
			if availCount[i] == 0 {
				return nil, false, i
			}
			s := int(sat[i])
			a := int(availCount[i])
			degree := degrees[i]
			if best == -1 ||
				s > bestSat ||
				(s == bestSat && a < bestAvail) ||
				(s == bestSat && a == bestAvail && degree > bestDegree) {
				bestPos = pos
				best = i
				bestSat = s
				bestAvail = a
				bestDegree = degree
			}
		}
		if best == -1 {
			return nil, false, -1
		}
		active[bestPos] = active[len(active)-1]
		active = active[:len(active)-1]

		avail := masks[best] &^ used[best]
		chosen := -1
		if p := groups[best].prefer; p >= 0 && avail&regBit(p) != 0 {
			chosen = p
		}
		if chosen == -1 {
			order := ga.regs.GPRAllocOrder
			if groups[best].cls.IsFloat() {
				order = ga.regs.FPRAllocOrder
			}
			for _, r := range order {
				if avail&regBit(r) != 0 {
					chosen = r
					break
				}
			}
		}
		if chosen == -1 {
			return nil, false, best
		}

		bit := regBit(chosen)
		colors[best] = chosen
		for wi, word := range groupAdj[best*adjWords : (best+1)*adjWords] {
			for word != 0 {
				b := bits.TrailingZeros64(word)
				nb := wi*64 + b
				if nb < ng && used[nb]&bit == 0 {
					used[nb] |= bit
					sat[nb]++
					if masks[nb]&bit != 0 {
						availCount[nb]--
					}
				}
				word &^= uint64(1) << uint(b)
			}
		}
	}
	return colors, true, -1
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
		if r.Kind == ir.RReg && ga.regs.CalleeSaved&regBit(int(r.Val)) != 0 {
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
