package opt

import (
	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// SCCP uses a simple constant lattice:
//
//	Top = not known yet
//	Con = exactly one constant value
//	Bot = not a single constant
//
// It is intentionally basic: branch conditions are not folded yet, so both
// successors of a conditional jump are still explored.
type LatticeKind int8

const (
	LatTop LatticeKind = iota
	LatCon
	LatBot
)

// LatticeState is the abstract value of one SSA temporary.
type LatticeState struct {
	Kind LatticeKind // lattice position: top, constant, or bottom
	Con  ir.Constant // constant payload when Kind is LatCon
}

// mergeLat combines two states at a control-flow join. Equal constants stay
// constant; different constants collapse to Bottom.
func mergeLat(s1, s2 LatticeState) LatticeState {
	if s1.Kind == LatBot || s2.Kind == LatBot {
		return LatticeState{Kind: LatBot}
	}
	if s1.Kind == LatTop {
		return s2
	}
	if s2.Kind == LatTop {
		return s1
	}
	if s1.Con.Val == s2.Con.Val {
		return s1
	}
	return LatticeState{Kind: LatBot}
}

// SCCP propagates constants and removes structurally unreachable blocks.
// The flow worklist follows control flow; the SSA worklist revisits users
// when a value's lattice state changes.
func SCCP(f *ir.Function) {
	if f.Start == nil {
		return
	}
	analysis.FillUse(f)
	states := make([]LatticeState, f.NTmp)
	for i := range states {
		states[i] = LatticeState{Kind: LatTop}
	}

	flowWL := []*ir.Block{f.Start}
	ssaWL := make(map[uint32]bool)
	blockExec := make([]bool, len(f.Blocks))

	for len(flowWL) > 0 || len(ssaWL) > 0 {
		if len(flowWL) > 0 {
			b := flowWL[0]
			flowWL = flowWL[1:]
			if b.Id >= uint32(len(blockExec)) {
				continue
			}
			if blockExec[b.Id] {
				continue
			}
			blockExec[b.Id] = true

			for _, p := range b.Phis {
				visitPhi(f, p, states, ssaWL)
			}
			for i := range b.Ins {
				visitIns(f, &b.Ins[i], states, ssaWL)
			}
			visitJump(b, &flowWL)
		} else if len(ssaWL) > 0 {
			var tid uint32
			for k := range ssaWL {
				tid = k
				delete(ssaWL, k)
				break
			}
			for _, use := range f.Temps[tid].Uses {
				if use.Bid >= uint32(len(blockExec)) || !blockExec[use.Bid] {
					continue
				}
				switch use.Kind {
				case ir.UPhi:
					visitPhi(f, use.Phi, states, ssaWL)
				case ir.UIns:
					visitIns(f, use.Ins, states, ssaWL)
				case ir.UJmp:
					visitJump(f.Blocks[use.Bid], &flowWL)
				}
			}
		}
	}
	transform(f, states)
}

// latEqual reports whether two lattice states describe the same value.
func latEqual(a, b LatticeState) bool {
	if a.Kind != b.Kind {
		return false
	}
	return a.Kind != LatCon || a.Con.Val == b.Con.Val
}

// visitPhi merges the lattice states of all phi arguments. States only move
// up the lattice; this keeps non-SSA input with cyclic definitions from
// oscillating forever.
func visitPhi(f *ir.Function, p *ir.Phi, states []LatticeState, ssaWL map[uint32]bool) {
	if !p.To.IsTmp() {
		return
	}
	res := LatticeState{Kind: LatTop}
	for _, arg := range p.Args {
		res = mergeLat(res, getLat(f, arg, states))
	}
	cur := states[p.To.Val]
	res = mergeLat(cur, res)
	if !latEqual(res, cur) {
		states[p.To.Val] = res
		ssaWL[p.To.Val] = true
	}
}

// getLat returns the abstract value of a reference. Constants are concrete
// values; temporaries use their current lattice state.
func getLat(f *ir.Function, r ir.Ref, states []LatticeState) LatticeState {
	if r.Kind == ir.RCon {
		return LatticeState{Kind: LatCon, Con: f.Constants[r.Val]}
	}
	if r.Kind == ir.RInt {
		return LatticeState{Kind: LatCon, Con: ir.Constant{Val: uint64(int32(r.Val))}}
	}
	if r.Kind == ir.RTmp {
		return states[r.Val]
	}
	return LatticeState{Kind: LatBot}
}

// visitIns evaluates one instruction when its operands are constants,
// otherwise it keeps the result unknown or Bottom.
func visitIns(f *ir.Function, ins *ir.Instruction, states []LatticeState, ssaWL map[uint32]bool) {
	if !ins.To.IsTmp() {
		return
	}
	s1 := getLat(f, ins.Arg[0], states)
	var s2 LatticeState
	hasArg2 := !ins.Arg[1].IsUndef()
	if hasArg2 {
		s2 = getLat(f, ins.Arg[1], states)
	}

	var res LatticeState
	if s1.Kind == LatBot || (hasArg2 && s2.Kind == LatBot) {
		res = LatticeState{Kind: LatBot}
	} else if s1.Kind == LatTop || (hasArg2 && s2.Kind == LatTop) {
		res = LatticeState{Kind: LatTop}
	} else if ins.Op == ir.Ocopy {
		res = s1
	} else {
		c, ok := Fold(f, ins.Op, ins.Cls, s1.Con, s2.Con)
		if ok {
			res = LatticeState{Kind: LatCon, Con: c}
		} else {
			res = LatticeState{Kind: LatBot}
		}
	}

	cur := states[ins.To.Val]
	res = mergeLat(cur, res)
	if !latEqual(res, cur) {
		states[ins.To.Val] = res
		ssaWL[ins.To.Val] = true
	}
}

func visitJump(b *ir.Block, flowWL *[]*ir.Block) {
	switch b.Jmp.Type {
	case ir.Jjmp:
		if b.S1 != nil {
			*flowWL = append(*flowWL, b.S1)
		}
	case ir.Jjnz:
		if b.S1 != nil {
			*flowWL = append(*flowWL, b.S1)
		}
		if b.S2 != nil {
			*flowWL = append(*flowWL, b.S2)
		}
	}
}

// transform applies the final lattice information: constants replace
// temporaries, folded instructions become NOPs, constant branches become
// unconditional jumps, and unreachable blocks are removed.
func transform(f *ir.Function, states []LatticeState) {
	cfgChanged := false
	for _, b := range f.Blocks {
		for _, p := range b.Phis {
			for i := range p.Args {
				if p.Args[i].IsTmp() {
					s := states[p.Args[i].Val]
					if s.Kind == LatCon {
						p.Args[i] = f.GetCon(s.Con.Val)
					}
				}
			}
		}
		for i := range b.Ins {
			ins := &b.Ins[i]
			for n := 0; n < 3; n++ {
				if ins.Arg[n].IsTmp() {
					s := states[ins.Arg[n].Val]
					if s.Kind == LatCon {
						ins.Arg[n] = f.GetCon(s.Con.Val)
					}
				}
			}
			if ins.To.IsTmp() && states[ins.To.Val].Kind == LatCon {
				ins.Op = ir.Onop
			}
		}
		if b.Jmp.Arg.IsTmp() {
			s := states[b.Jmp.Arg.Val]
			if s.Kind == LatCon {
				b.Jmp.Arg = f.GetCon(s.Con.Val)
			}
		}
	}

	reachable, edges := reachableSCCP(f, states)
	var blocks []*ir.Block
	for _, b := range f.Blocks {
		if !reachable[b] {
			continue
		}

		// Drop phi arguments that arrive on edges which are not executed
		// after branch folding.
		var phis []*ir.Phi
		for _, p := range b.Phis {
			var args []ir.Ref
			var blks []*ir.Block
			for i, arg := range p.Args {
				if i >= len(p.Blks) {
					break
				}
				pred := p.Blks[i]
				if pred != nil && edges[[2]uint32{pred.Id, b.Id}] {
					args = append(args, arg)
					blks = append(blks, pred)
				}
			}
			if len(args) == 0 {
				continue
			}
			p.Args = args
			p.Blks = blks
			phis = append(phis, p)
		}
		b.Phis = phis

		// Fold a constant conditional branch into an unconditional jump.
		if b.Jmp.Type == ir.Jjnz {
			if s := getLat(f, b.Jmp.Arg, states); s.Kind == LatCon {
				var target *ir.Block
				if s.Con.Val != 0 {
					target = b.S1
				} else {
					target = b.S2
				}
				if target != nil {
					b.Jmp.Type = ir.Jjmp
					b.Jmp.Arg = ir.Undef
					b.S1 = target
					b.S2 = nil
					cfgChanged = true
				}
			}
		}

		blocks = append(blocks, b)
	}
	if len(blocks) != len(f.Blocks) {
		cfgChanged = true
	}
	f.Blocks = blocks
	f.NBlk = uint32(len(blocks))

	// Argument/constant rewriting changes use lists and liveness, but only a
	// removed edge or block invalidates RPO IDs, predecessors, and dominators.
	analysis.FillUse(f)
	if cfgChanged {
		analysis.FillPreds(f)
		analysis.FillRPO(f)
		analysis.FillDom(f)
		analysis.FillFron(f)
	}
	analysis.Liveness(f)
}

func jumpTargets(f *ir.Function, b *ir.Block, states []LatticeState) []*ir.Block {
	switch b.Jmp.Type {
	case ir.Jjmp:
		if b.S1 != nil {
			return []*ir.Block{b.S1}
		}
	case ir.Jjnz:
		if s := getLat(f, b.Jmp.Arg, states); s.Kind == LatCon {
			if s.Con.Val != 0 {
				if b.S1 != nil {
					return []*ir.Block{b.S1}
				}
			} else if b.S2 != nil {
				return []*ir.Block{b.S2}
			}
			return nil
		}
		var out []*ir.Block
		if b.S1 != nil {
			out = append(out, b.S1)
		}
		if b.S2 != nil {
			out = append(out, b.S2)
		}
		return out
	}
	return nil
}

func reachableSCCP(f *ir.Function, states []LatticeState) (map[*ir.Block]bool, map[[2]uint32]bool) {
	reachable := make(map[*ir.Block]bool)
	edges := make(map[[2]uint32]bool)
	stack := []*ir.Block{f.Start}
	for len(stack) > 0 {
		b := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if b == nil || reachable[b] {
			continue
		}
		reachable[b] = true
		for _, s := range jumpTargets(f, b, states) {
			if s == nil {
				continue
			}
			edges[[2]uint32{b.Id, s.Id}] = true
			if !reachable[s] {
				stack = append(stack, s)
			}
		}
	}
	return reachable, edges
}
