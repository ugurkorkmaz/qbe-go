package opt

import (
	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

type constBytes struct {
	known []bool
	data  []byte
}

type constState map[uint32]*constBytes

func newConstBytes(size int) *constBytes {
	return &constBytes{
		known: make([]bool, size),
		data:  make([]byte, size),
	}
}

func (b *constBytes) clear(off, width int) {
	if b == nil || off < 0 || width <= 0 {
		return
	}
	end := off + width
	if end > len(b.known) {
		end = len(b.known)
	}
	for i := off; i < end; i++ {
		b.known[i] = false
	}
}

func (b *constBytes) set(off int, value []byte) {
	if b == nil || off < 0 {
		return
	}
	for i, v := range value {
		if off+i >= len(b.known) {
			break
		}
		b.data[off+i] = v
		b.known[off+i] = true
	}
}

func (b *constBytes) load(off, width int) ([]byte, bool) {
	if b == nil || off < 0 || width <= 0 || off+width > len(b.known) {
		return nil, false
	}
	out := make([]byte, width)
	for i := 0; i < width; i++ {
		if !b.known[off+i] {
			return nil, false
		}
		out[i] = b.data[off+i]
	}
	return out, true
}

func cloneConstState(in constState) constState {
	out := make(constState, len(in))
	for id, state := range in {
		c := newConstBytes(len(state.known))
		copy(c.known, state.known)
		copy(c.data, state.data)
		out[id] = c
	}
	pruneConstState(out)
	return out
}

func pruneConstState(states constState) {
	for id, state := range states {
		any := false
		for _, known := range state.known {
			if known {
				any = true
				break
			}
		}
		if !any {
			delete(states, id)
		}
	}
}

func mergeConstStates(a, b constState) constState {
	if len(a) == 0 || len(b) == 0 {
		return constState{}
	}
	out := cloneConstState(a)
	for id, state := range out {
		other := b[id]
		if other == nil || len(other.known) != len(state.known) {
			delete(out, id)
			continue
		}
		for i := range state.known {
			if !state.known[i] || !other.known[i] || state.data[i] != other.data[i] {
				state.known[i] = false
			}
		}
	}
	pruneConstState(out)
	return out
}

func constStatesEqual(a, b constState) bool {
	if len(a) != len(b) {
		return false
	}
	for id, state := range a {
		other := b[id]
		if other == nil || len(state.known) != len(other.known) {
			return false
		}
		for i := range state.known {
			if state.known[i] != other.known[i] {
				return false
			}
			if state.known[i] && state.data[i] != other.data[i] {
				return false
			}
		}
	}
	return true
}

// FoldConstantMemory replaces loads from non-escaping local allocations with
// constants when every byte of the load is known from constant stores on all
// incoming paths. A forward dataflow pass carries known bytes across blocks;
// the final walk rewrites loads and tracks constant copies within each block.
func FoldConstantMemory(f *ir.Function) bool {
	if !analysis.IsSSA(f) {
		return false
	}
	hasAlloc := false
	for _, b := range f.Blocks {
		for i := range b.Ins {
			switch b.Ins[i].Op {
			case ir.Oalloc4, ir.Oalloc8, ir.Oalloc16:
				hasAlloc = true
			}
			if hasAlloc {
				break
			}
		}
		if hasAlloc {
			break
		}
	}
	if !hasAlloc {
		return false
	}
	analysis.FillPreds(f)
	alias := newMemoryAlias(f)

	sizes := make(map[uint32]int)
	for _, b := range f.Blocks {
		for i := range b.Ins {
			ins := &b.Ins[i]
			switch ins.Op {
			case ir.Oalloc4, ir.Oalloc8, ir.Oalloc16:
				if ins.To.IsTmp() {
					if size, ok := alias.constInt(ins.Arg[0]); ok && size > 0 {
						sizes[ins.To.Val] = int(size)
					}
				}
			}
		}
	}

	index := make(map[*ir.Block]int, len(f.Blocks))
	for i, b := range f.Blocks {
		index[b] = i
	}
	entries := make([]constState, len(f.Blocks))
	outs := make([]constState, len(f.Blocks))
	for i := range outs {
		entries[i] = constState{}
		outs[i] = constState{}
	}

	changed := true
	for changed {
		changed = false
		for i, b := range f.Blocks {
			entry := constState{}
			if b != f.Start && len(b.Pred) > 0 {
				entry = cloneConstState(outs[index[b.Pred[0]]])
				for _, pred := range b.Pred[1:] {
					entry = mergeConstStates(entry, outs[index[pred]])
				}
			}
			entries[i] = entry
			out := transferConstBlock(f, alias, sizes, b, entry)
			if !constStatesEqual(out, outs[i]) {
				outs[i] = out
				changed = true
			}
		}
	}

	rewritten := false
	for i, b := range f.Blocks {
		states := cloneConstState(entries[i])
		knownConst := make(map[uint32]uint64)
		for j := range b.Ins {
			ins := &b.Ins[j]
			if ins.Op == ir.Onop {
				continue
			}

			if ins.Op == ir.Oblit {
				if id, off, ok := localStoreLoc(alias, ins.Arg[1], ins.Off); ok {
					state := localBytes(states, sizes, id)
					if size, ok := alias.constInt(ins.Arg[2]); ok && size >= 0 {
						state.clear(off, int(size))
					} else {
						state.clear(0, sizes[id])
					}
				}
				delete(knownConst, ins.To.Val)
				continue
			}

			if isStore(ins.Op) {
				if id, off, ok := localStoreLoc(alias, ins.Arg[1], ins.Off); ok {
					state := localBytes(states, sizes, id)
					width := storeWidth(ins.Op)
					value, ok := constValue(f, ins.Arg[0], knownConst)
					if ok {
						state.set(off, littleEndian(value, width))
					} else {
						state.clear(off, width)
					}
				}
				continue
			}

			if isMemoryRead(ins.Op) {
				width := loadWidth(ins.Op, ins.Cls)
				if width > 0 {
					if id, off, ok := localLoadLoc(alias, ins.Arg[0], ins.Off); ok {
						if state := states[id]; state != nil {
							if raw, ok := state.load(off, width); ok {
								if value, ok := loadedConstant(ins, raw); ok {
									ins.Op = ir.Ocopy
									ins.Arg = [3]ir.Ref{f.GetCon(value), ir.Undef, ir.Undef}
									ins.Off = 0
									knownConst[ins.To.Val] = value
									rewritten = true
									continue
								}
							}
						}
					}
				}
				delete(knownConst, ins.To.Val)
				continue
			}

			if ins.Op == ir.Ocopy && ins.To.IsTmp() {
				if value, ok := constValue(f, ins.Arg[0], knownConst); ok {
					knownConst[ins.To.Val] = value
				} else {
					delete(knownConst, ins.To.Val)
				}
				continue
			}
			if ins.To.IsTmp() {
				delete(knownConst, ins.To.Val)
			}
		}
	}

	if rewritten {
		analysis.Liveness(f)
	}
	return rewritten
}

func localBytes(states constState, sizes map[uint32]int, id uint32) *constBytes {
	if state := states[id]; state != nil {
		return state
	}
	if sizes[id] <= 0 {
		return nil
	}
	state := newConstBytes(sizes[id])
	states[id] = state
	return state
}

func transferConstBlock(f *ir.Function, alias *memoryAlias, sizes map[uint32]int, b *ir.Block, entry constState) constState {
	states := cloneConstState(entry)
	knownConst := make(map[uint32]uint64)

	for i := range b.Ins {
		ins := &b.Ins[i]
		if ins.Op == ir.Onop {
			continue
		}
		if ins.Op == ir.Oblit {
			if id, off, ok := localStoreLoc(alias, ins.Arg[1], ins.Off); ok {
				state := localBytes(states, sizes, id)
				if size, ok := alias.constInt(ins.Arg[2]); ok && size >= 0 {
					state.clear(off, int(size))
				} else {
					state.clear(0, sizes[id])
				}
			}
			delete(knownConst, ins.To.Val)
			continue
		}
		if isStore(ins.Op) {
			if id, off, ok := localStoreLoc(alias, ins.Arg[1], ins.Off); ok {
				state := localBytes(states, sizes, id)
				width := storeWidth(ins.Op)
				value, ok := constValue(f, ins.Arg[0], knownConst)
				if ok {
					state.set(off, littleEndian(value, width))
				} else {
					state.clear(off, width)
				}
			}
			continue
		}
		if isMemoryRead(ins.Op) {
			width := loadWidth(ins.Op, ins.Cls)
			if width > 0 {
				if id, off, ok := localLoadLoc(alias, ins.Arg[0], ins.Off); ok {
					if state := states[id]; state != nil {
						if raw, ok := state.load(off, width); ok {
							if value, ok := loadedConstant(ins, raw); ok {
								knownConst[ins.To.Val] = value
								continue
							}
						}
					}
				}
			}
			delete(knownConst, ins.To.Val)
			continue
		}
		if ins.Op == ir.Ocopy && ins.To.IsTmp() {
			if value, ok := constValue(f, ins.Arg[0], knownConst); ok {
				knownConst[ins.To.Val] = value
			} else {
				delete(knownConst, ins.To.Val)
			}
			continue
		}
		if ins.To.IsTmp() {
			delete(knownConst, ins.To.Val)
		}
	}
	pruneConstState(states)
	return states
}

func localStoreLoc(alias *memoryAlias, addr ir.Ref, off int32) (uint32, int, bool) {
	if !stableAddress(alias.f, addr) {
		return 0, 0, false
	}
	root, base, ok := alias.locate(addr)
	if !ok {
		return 0, 0, false
	}
	id, isAlloc := allocRootID(root)
	if !isAlloc || !alias.localAllocs[id] {
		return 0, 0, false
	}
	return id, int(base) + int(off), true
}

func localLoadLoc(alias *memoryAlias, addr ir.Ref, off int32) (uint32, int, bool) {
	if !stableAddress(alias.f, addr) {
		return 0, 0, false
	}
	root, base, ok := alias.locate(addr)
	if !ok {
		return 0, 0, false
	}
	id, isAlloc := allocRootID(root)
	if !isAlloc || !alias.localAllocs[id] {
		return 0, 0, false
	}
	return id, int(base) + int(off), true
}

func constValue(f *ir.Function, r ir.Ref, known map[uint32]uint64) (uint64, bool) {
	switch r.Kind {
	case ir.RInt:
		return uint64(int64(int32(r.Val))), true
	case ir.RCon:
		if int(r.Val) < len(f.Constants) {
			return f.Constants[r.Val].Val, true
		}
	case ir.RTmp:
		value, ok := known[r.Val]
		return value, ok
	}
	return 0, false
}

func littleEndian(value uint64, width int) []byte {
	out := make([]byte, width)
	for i := 0; i < width && i < 8; i++ {
		out[i] = byte(value >> (8 * i))
	}
	return out
}

func loadedConstant(ins *ir.Instruction, raw []byte) (uint64, bool) {
	var value uint64
	for i, b := range raw {
		if i >= 8 {
			return 0, false
		}
		value |= uint64(b) << (8 * i)
	}
	switch ins.Op {
	case ir.Oload:
		return value, true
	case ir.Oloadub, ir.Oloaduh, ir.Oloaduw:
		return value, true
	case ir.Oloadsb:
		return uint64(int64(int8(value))), true
	case ir.Oloadsh:
		return uint64(int64(int16(value))), true
	case ir.Oloadsw:
		if ins.Cls == ir.Kl {
			return uint64(int64(int32(value))), true
		}
		return value, true
	}
	return 0, false
}
