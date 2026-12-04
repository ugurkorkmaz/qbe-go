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
	Kind LatticeKind
	Con  ir.Constant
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
	edgeExec := make(map[string]bool)

	for len(flowWL) > 0 || len(ssaWL) > 0 {
		if len(flowWL) > 0 {
			b := flowWL[0]
			flowWL = flowWL[1:]
			if blockExec[b.Id] {
				continue
			}
			blockExec[b.Id] = true

			for _, p := range b.Phis {
				visitPhi(f, p, states, edgeExec, ssaWL)
			}
			for i := range b.Ins {
				visitIns(f, &b.Ins[i], states, ssaWL)
			}
			visitJump(b, states, &flowWL, edgeExec)
		} else if len(ssaWL) > 0 {
			var tid uint32
			for k := range ssaWL {
				tid = k
				delete(ssaWL, k)
				break
			}
			for _, use := range f.Temps[tid].Uses {
				if !blockExec[use.Bid] {
					continue
				}
				switch use.Kind {
				case ir.UPhi:
					visitPhi(f, use.Phi, states, edgeExec, ssaWL)
				case ir.UIns:
					visitIns(f, use.Ins, states, ssaWL)
				case ir.UJmp:
					visitJump(f.Blocks[use.Bid], states, &flowWL, edgeExec)
				}
			}
		}
	}
	transform(f, states, blockExec)
}

// visitPhi merges the lattice states of all phi arguments.
func visitPhi(f *ir.Function, p *ir.Phi, states []LatticeState, edgeExec map[string]bool, ssaWL map[uint32]bool) {
	if !p.To.IsTmp() {
		return
	}
	res := LatticeState{Kind: LatTop}
	for _, arg := range p.Args {
		res = mergeLat(res, getLat(f, arg, states))
	}
	if res.Kind != states[p.To.Val].Kind || (res.Kind == LatCon && res.Con.Val != states[p.To.Val].Con.Val) {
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

	if res.Kind != states[ins.To.Val].Kind || (res.Kind == LatCon && res.Con.Val != states[ins.To.Val].Con.Val) {
		states[ins.To.Val] = res
		ssaWL[ins.To.Val] = true
	}
}

func visitJump(b *ir.Block, states []LatticeState, flowWL *[]*ir.Block, edgeExec map[string]bool) {
	if b.S1 != nil {
		*flowWL = append(*flowWL, b.S1)
	}
	if b.S2 != nil {
		*flowWL = append(*flowWL, b.S2)
	}
}

// transform applies the final lattice information: constants replace
// temporaries, folded instructions become NOPs, and blocks that were never
// reachable are emptied.
func transform(f *ir.Function, states []LatticeState, blockExec []bool) {
	for _, b := range f.Blocks {
		if !blockExec[b.Id] {
			b.Ins = nil
			b.Phis = nil
			b.Jmp = ir.Jump{Type: ir.Jxxx}
			continue
		}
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
	analysis.Liveness(f)
}
