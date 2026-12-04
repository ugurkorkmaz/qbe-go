package opt

import (
	"sort"
	"strconv"
	"strings"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// stackAccess is one load or store through a promotable allocation.
type stackAccess struct {
	ins   *ir.Instruction
	block *ir.Block
	off   int
	width int
	store bool
	cls   ir.Class
}

// stackField is one independently promoted offset inside an allocation.
type stackField struct {
	off    int
	width  int
	cls    ir.Class
	tmp    ir.Ref
	stores []*stackAccess
	loads  []*stackAccess
}

// stackPromotion records an allocation that can be replaced by scalar SSA
// values. chain contains the allocation and address-arithmetic instructions
// that become dead after the memory accesses are rewritten.
type stackPromotion struct {
	chain      map[*ir.Instruction]bool
	fields     []*stackField
	deadStores []*ir.Instruction
}

// PromoteAllocs eliminates small stack allocations whose address never
// escapes. Loads and stores through the allocation become ordinary SSA values;
// a final SSA construction inserts loop-carried phis where necessary.
//
// This is the stack-slot counterpart of mem2reg. It is intentionally limited
// to SSA input and to allocations whose accesses use constant offsets and
// compatible widths.
func PromoteAllocs(f *ir.Function) bool {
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
	if !hasAlloc || !analysis.IsSSA(f) {
		return false
	}

	analysis.FillPreds(f)
	alias := newMemoryAlias(f)

	type allocInfo struct {
		ins   *ir.Instruction
		size  int
		accs  []*stackAccess
		known bool
	}
	allocs := make(map[uint32]*allocInfo)
	for _, b := range f.Blocks {
		for i := range b.Ins {
			ins := &b.Ins[i]
			switch ins.Op {
			case ir.Oalloc4, ir.Oalloc8, ir.Oalloc16:
				if !ins.To.IsTmp() {
					continue
				}
				size, ok := alias.constInt(ins.Arg[0])
				if !ok || size <= 0 {
					continue
				}
				allocs[ins.To.Val] = &allocInfo{ins: ins, size: int(size), known: true}
			}
		}
	}
	if len(allocs) == 0 {
		return false
	}

	for _, b := range f.Blocks {
		for i := range b.Ins {
			ins := &b.Ins[i]
			var (
				root  string
				off   int64
				width int
				store bool
				ok    bool
			)
			switch {
			case isMemoryRead(ins.Op):
				root, off, ok = alias.locate(ins.Arg[0])
				if ok {
					off += int64(ins.Off)
					width = loadWidth(ins.Op, ins.Cls)
				}
			case isStore(ins.Op):
				root, off, width, ok = alias.storeLoc(ins)
				store = true
			default:
				continue
			}
			if !ok || width <= 0 {
				continue
			}
			id, isAlloc := allocRootID(root)
			if !isAlloc {
				continue
			}
			info := allocs[id]
			if info == nil || !info.known {
				continue
			}
			cls := ins.Cls
			if store {
				cls = storeClass(ins.Op)
			}
			info.accs = append(info.accs, &stackAccess{
				ins:   ins,
				block: b,
				off:   int(off),
				width: width,
				store: store,
				cls:   cls,
			})
		}
	}

	var promotions []*stackPromotion
	for id, info := range allocs {
		if len(info.accs) == 0 {
			// An allocation with no accesses but also no escaping uses can be
			// dropped. The use check below is still required for allocs that
			// are only used by dead address arithmetic.
			if info.known && f.Temps[id].NUse == 0 {
				info.ins.Op = ir.Onop
				promotions = append(promotions, &stackPromotion{})
			}
			continue
		}

		chain, ok := validateAllocChain(f, id, info.ins, false)
		if !ok {
			continue
		}

		hasLoad := false
		for _, access := range info.accs {
			if !access.store {
				hasLoad = true
				break
			}
		}
		if !hasLoad {
			// No remaining reader can observe these stores. The allocation
			// address does not escape, so the whole object is dead.
			dead := make([]*ir.Instruction, 0, len(info.accs))
			for _, access := range info.accs {
				dead = append(dead, access.ins)
			}
			promotions = append(promotions, &stackPromotion{
				chain:      chain,
				deadStores: dead,
			})
			continue
		}

		fields, ok := buildStackFields(info.accs, info.size)
		if !ok {
			continue
		}
		valid := true
		for _, field := range fields {
			if len(field.loads) > 0 && !definitelyInitialized(f, field) {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		promotions = append(promotions, &stackPromotion{
			chain:  chain,
			fields: fields,
		})
	}
	if len(promotions) == 0 {
		return false
	}

	var promotedTemps []uint32
	for _, p := range promotions {
		for _, ins := range p.deadStores {
			*ins = ir.Instruction{Op: ir.Onop}
		}
		if len(p.fields) == 0 {
			for ins := range p.chain {
				*ins = ir.Instruction{Op: ir.Onop}
			}
			continue
		}
		for _, field := range p.fields {
			field.tmp = f.NewTmp("stack", field.cls)
			promotedTemps = append(promotedTemps, field.tmp.Val)
			for _, access := range field.stores {
				value := access.ins.Arg[0]
				*access.ins = ir.Instruction{
					Op:  ir.Ocopy,
					Cls: field.cls,
					To:  field.tmp,
					Arg: [3]ir.Ref{value, ir.Undef, ir.Undef},
				}
			}
			for _, access := range field.loads {
				to := access.ins.To
				*access.ins = ir.Instruction{
					Op:  ir.Ocopy,
					Cls: field.cls,
					To:  to,
					Arg: [3]ir.Ref{field.tmp, ir.Undef, ir.Undef},
				}
			}
		}
		for ins := range p.chain {
			*ins = ir.Instruction{Op: ir.Onop}
		}
	}

	// MemoryOpt and ABI-less parser input use the zero Ref as "no result".
	// SSA construction treats every RTmp as a real variable, so normalize it
	// before inserting phis.
	for _, b := range f.Blocks {
		for i := range b.Ins {
			ins := &b.Ins[i]
			if ins.To.IsTmp() && ins.To.Val == 0 {
				ins.To = ir.Undef
			}
		}
	}
	analysis.SSAForTemps(f, promotedTemps)
	return true
}

func allocRootID(root string) (uint32, bool) {
	const prefix = "alloc:"
	if !strings.HasPrefix(root, prefix) {
		return 0, false
	}
	id, err := strconv.ParseUint(root[len(prefix):], 10, 32)
	if err != nil {
		return 0, false
	}
	return uint32(id), true
}

// validateAllocChain checks that the allocation address is only used for
// constant address arithmetic and memory accesses. Any other use means the
// address may escape, so promotion would be unsound.
func validateAllocChain(f *ir.Function, id uint32, alloc *ir.Instruction, allowBlit bool) (map[*ir.Instruction]bool, bool) {
	chain := map[*ir.Instruction]bool{alloc: true}
	seen := map[uint32]bool{id: true}
	queue := []uint32{id}

	for len(queue) > 0 {
		t := queue[0]
		queue = queue[1:]
		for _, use := range f.Temps[t].Uses {
			if use.Kind != ir.UIns || use.Ins == nil {
				return nil, false
			}
			ins := use.Ins
			if ins.Op == ir.Onop {
				continue
			}
			switch {
			case isMemoryRead(ins.Op):
				if loadWidth(ins.Op, ins.Cls) == 0 || !onlyRefAt(ins, t, 0) {
					return nil, false
				}
			case isStore(ins.Op):
				if storeWidth(ins.Op) == 0 || !onlyRefAt(ins, t, 1) {
					return nil, false
				}
			case ins.Op == ir.Oblit:
				if !allowBlit || !onlyRefAt(ins, t, 0, 1) {
					return nil, false
				}
			case ins.Op == ir.Oadd:
				if ins.To.IsTmp() &&
					((ins.Arg[0].IsTmp() && ins.Arg[0].Val == t && isConstRef(ins.Arg[1])) ||
						(ins.Arg[1].IsTmp() && ins.Arg[1].Val == t && isConstRef(ins.Arg[0]))) &&
					onlyRefAt(ins, t, 0, 1) {
					if !seen[ins.To.Val] {
						seen[ins.To.Val] = true
						queue = append(queue, ins.To.Val)
					}
					chain[ins] = true
				} else {
					return nil, false
				}
			case ins.Op == ir.Osub:
				if ins.To.IsTmp() && ins.Arg[0].IsTmp() && ins.Arg[0].Val == t && isConstRef(ins.Arg[1]) && onlyRefAt(ins, t, 0) {
					if !seen[ins.To.Val] {
						seen[ins.To.Val] = true
						queue = append(queue, ins.To.Val)
					}
					chain[ins] = true
				} else {
					return nil, false
				}
			case ins.Op == ir.Ocopy:
				if ins.To.IsTmp() && ins.Arg[0].IsTmp() && ins.Arg[0].Val == t && onlyRefAt(ins, t, 0) {
					if !seen[ins.To.Val] {
						seen[ins.To.Val] = true
						queue = append(queue, ins.To.Val)
					}
					chain[ins] = true
				} else {
					return nil, false
				}
			default:
				return nil, false
			}
		}
	}
	return chain, true
}

func onlyRefAt(ins *ir.Instruction, t uint32, allowed ...int) bool {
	for i, arg := range ins.Arg {
		if !arg.IsTmp() || arg.Val != t {
			continue
		}
		found := false
		for _, n := range allowed {
			if i == n {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func isConstRef(r ir.Ref) bool {
	return r.Kind == ir.RInt || r.Kind == ir.RCon
}

func storeClass(op ir.Opcode) ir.Class {
	switch op {
	case ir.Ostoreb, ir.Ostoreh, ir.Ostorew:
		return ir.Kw
	case ir.Ostores:
		return ir.Ks
	case ir.Ostored:
		return ir.Kd
	default:
		return ir.Kl
	}
}

func buildStackFields(accesses []*stackAccess, size int) ([]*stackField, bool) {
	byOff := make(map[int]*stackField)
	for _, access := range accesses {
		if access.off < 0 || access.width <= 0 || access.off+access.width > size {
			return nil, false
		}
		if !access.store {
			continue
		}
		if field, ok := byOff[access.off]; ok {
			if field.width != access.width || field.cls != access.cls {
				return nil, false
			}
			field.stores = append(field.stores, access)
			continue
		}
		byOff[access.off] = &stackField{
			off:    access.off,
			width:  access.width,
			cls:    access.cls,
			stores: []*stackAccess{access},
		}
	}
	for _, access := range accesses {
		if access.store {
			continue
		}
		field, ok := byOff[access.off]
		if !ok || field.width != access.width || !compatibleStackLoad(access.ins, field) {
			return nil, false
		}
		field.loads = append(field.loads, access)
	}

	fields := make([]*stackField, 0, len(byOff))
	for _, field := range byOff {
		fields = append(fields, field)
	}
	sort.Slice(fields, func(i, j int) bool { return fields[i].off < fields[j].off })
	for i := 1; i < len(fields); i++ {
		if fields[i].off < fields[i-1].off+fields[i-1].width {
			return nil, false
		}
	}
	return fields, true
}

// compatibleStackLoad reports whether a load returns exactly the bits stored
// in a field. Sign/zero-extending byte and halfword loads are excluded because
// the upper bits of the original store operand are not part of the field.
func compatibleStackLoad(ins *ir.Instruction, field *stackField) bool {
	switch ins.Op {
	case ir.Oload:
		return ins.Cls == field.cls && loadWidth(ins.Op, ins.Cls) == field.width
	case ir.Oloaduw, ir.Oloadsw:
		return field.cls == ir.Kw && field.width == 4 && ins.Cls == ir.Kw
	default:
		return false
	}
}

// definitelyInitialized checks that every load of field is dominated by a
// store on every path to that load.
func definitelyInitialized(f *ir.Function, field *stackField) bool {
	storeSet := make(map[*ir.Instruction]bool, len(field.stores))
	for _, access := range field.stores {
		storeSet[access.ins] = true
	}
	loadSet := make(map[*ir.Instruction]bool, len(field.loads))
	for _, access := range field.loads {
		loadSet[access.ins] = true
	}
	hasStore := make(map[*ir.Block]bool)
	for _, access := range field.stores {
		hasStore[access.block] = true
	}

	in := make(map[*ir.Block]bool, len(f.Blocks))
	out := make(map[*ir.Block]bool, len(f.Blocks))
	// Definite initialization is a forward must-analysis. Start from the
	// optimistic top element and iterate downward; starting from false can
	// miss a loop where a store reaches every path around the back-edge.
	for _, b := range f.Blocks {
		out[b] = true
	}
	changed := true
	for changed {
		changed = false
		for _, b := range f.Blocks {
			initialized := false
			if b != f.Start && len(b.Pred) > 0 {
				initialized = true
				for _, pred := range b.Pred {
					if !out[pred] {
						initialized = false
						break
					}
				}
			}
			in[b] = initialized
			next := initialized || hasStore[b]
			if next != out[b] {
				out[b] = next
				changed = true
			}
		}
	}

	for _, b := range f.Blocks {
		initialized := in[b]
		for i := range b.Ins {
			ins := &b.Ins[i]
			if storeSet[ins] {
				initialized = true
				continue
			}
			if loadSet[ins] && !initialized {
				return false
			}
		}
	}
	return true
}
