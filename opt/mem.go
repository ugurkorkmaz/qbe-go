package opt

import (
	"fmt"
	"strings"

	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// memDef is the part of an instruction that address canonicalization needs.
// Only the first two operands are ever inspected; keeping them here avoids
// copying whole instructions into a hash map.
type memDef struct {
	op         ir.Opcode
	arg0, arg1 ir.Ref
}

// memoryAlias canonicalizes simple address expressions. It is deliberately
// conservative: any address whose base cannot be traced to an allocation,
// symbol, frame location, or argument is reported as unknown. An unknown
// store invalidates every remembered load.
type memoryAlias struct {
	f           *ir.Function
	defs        []memDef
	localAllocs []bool
}

func newMemoryAlias(f *ir.Function) *memoryAlias {
	defs := make([]memDef, f.NTmp)
	hasAlloc := false
	for _, b := range f.Blocks {
		for i := range b.Ins {
			ins := &b.Ins[i]
			if ins.Op == ir.Onop {
				continue
			}
			if ins.To.IsTmp() && ins.To.Val < f.NTmp {
				defs[ins.To.Val] = memDef{op: ins.Op, arg0: ins.Arg[0], arg1: ins.Arg[1]}
			}
			switch ins.Op {
			case ir.Oalloc4, ir.Oalloc8, ir.Oalloc16:
				hasAlloc = true
			}
		}
	}

	a := &memoryAlias{
		f:           f,
		defs:        defs,
		localAllocs: make([]bool, f.NTmp),
	}
	if !hasAlloc {
		return a
	}

	// Address-chain validation needs fresh use lists. Parameters are useful
	// alias roots, and non-escaping allocations are disjoint from every other
	// root, so both classifications feed into the same analysis.
	analysis.FillUse(f)
	for _, b := range f.Blocks {
		for i := range b.Ins {
			ins := &b.Ins[i]
			switch ins.Op {
			case ir.Oalloc4, ir.Oalloc8, ir.Oalloc16:
				if !ins.To.IsTmp() || f.Temps[ins.To.Val].NDef != 1 {
					continue
				}
				if _, ok := validateAllocChain(f, ins.To.Val, ins, true); ok {
					a.localAllocs[ins.To.Val] = true
				}
			}
		}
	}
	return a
}

func (a *memoryAlias) constInt(r ir.Ref) (int64, bool) {
	switch r.Kind {
	case ir.RInt:
		return int64(int32(r.Val)), true
	case ir.RCon:
		if int(r.Val) < len(a.f.Constants) {
			return int64(a.f.Constants[r.Val].Val), true
		}
	}
	return 0, false
}

func (a *memoryAlias) locate(r ir.Ref) (string, int64, bool) {
	return a.locateDepth(r, 0)
}

// stableAddress reports whether every temporary in an address expression has
// exactly one definition. LowerBlits and constant-memory folding operate on
// linear instruction order and must not follow a redefined address temporary.
func stableAddress(f *ir.Function, r ir.Ref) bool {
	return stableAddressDepth(f, r, 0)
}

func stableAddressDepth(f *ir.Function, r ir.Ref, depth int) bool {
	if depth > len(f.Temps)+1 {
		return false
	}
	switch r.Kind {
	case ir.RSym, ir.RFrame, ir.RSlot, ir.RArg, ir.RCon, ir.RInt:
		return true
	case ir.RTmp:
		if r.Val >= uint32(len(f.Temps)) || f.Temps[r.Val].NDef != 1 {
			return false
		}
		def := f.Temps[r.Val].Def
		if def == nil {
			return false
		}
		switch def.Op {
		case ir.Oalloc4, ir.Oalloc8, ir.Oalloc16, ir.Opar, ir.Oparc, ir.Opare, ir.Otlsaddr:
			return true
		case ir.Ocopy:
			return stableAddressDepth(f, def.Arg[0], depth+1)
		case ir.Oadd:
			if isConstRef(def.Arg[1]) {
				return stableAddressDepth(f, def.Arg[0], depth+1)
			}
			if isConstRef(def.Arg[0]) {
				return stableAddressDepth(f, def.Arg[1], depth+1)
			}
		case ir.Osub:
			if isConstRef(def.Arg[1]) {
				return stableAddressDepth(f, def.Arg[0], depth+1)
			}
		}
	}
	return false
}

func (a *memoryAlias) locateDepth(r ir.Ref, depth int) (string, int64, bool) {
	if depth > len(a.defs)+1 {
		return "", 0, false
	}

	switch r.Kind {
	case ir.RSym:
		return fmt.Sprintf("sym:%d", r.Val), 0, true
	case ir.RFrame:
		return fmt.Sprintf("frame:%d", r.Val), 0, true
	case ir.RSlot:
		return fmt.Sprintf("slot:%d", r.Val), 0, true
	case ir.RArg:
		return fmt.Sprintf("arg:%d", r.Val), 0, true
	case ir.RCon, ir.RInt:
		return fmt.Sprintf("abs:%d:%d", r.Kind, r.Val), 0, true
	case ir.RTmp:
		if r.Val >= uint32(len(a.defs)) || a.defs[r.Val].op == ir.Oxxx {
			return "", 0, false
		}
		def := &a.defs[r.Val]
		switch def.op {
		case ir.Oalloc4, ir.Oalloc8, ir.Oalloc16:
			return fmt.Sprintf("alloc:%d", r.Val), 0, true
		case ir.Ocopy:
			return a.locateDepth(def.arg0, depth+1)
		case ir.Oadd:
			if off, ok := a.constInt(def.arg1); ok {
				base, baseOff, ok := a.locateDepth(def.arg0, depth+1)
				return base, baseOff + off, ok
			}
			if off, ok := a.constInt(def.arg0); ok {
				base, baseOff, ok := a.locateDepth(def.arg1, depth+1)
				return base, baseOff + off, ok
			}
		case ir.Osub:
			if off, ok := a.constInt(def.arg1); ok {
				base, baseOff, ok := a.locateDepth(def.arg0, depth+1)
				return base, baseOff - off, ok
			}
		case ir.Otlsaddr:
			if def.arg0.Kind == ir.RSym {
				return fmt.Sprintf("tls:%d", def.arg0.Val), 0, true
			}
		case ir.Opar, ir.Oparc, ir.Opare:
			return fmt.Sprintf("param:%d", r.Val), 0, true
		}
	}
	return "", 0, false
}

type memKey struct {
	root  string
	off   int64
	op    ir.Opcode
	cls   ir.Class
	exact bool
}

func (a *memoryAlias) loadKey(ins *ir.Instruction) (memKey, bool) {
	root, off, exact := a.locate(ins.Arg[0])
	if !exact {
		addr := ins.Arg[0]
		if addr.IsUndef() {
			return memKey{}, false
		}
		// We can still CSE identical syntactic addresses (for example two
		// loads from the same pointer parameter). Such a key is not exact:
		// any store to a known location also invalidates it because the
		// unknown address may point there.
		root = "expr:" + addr.String()
		off = 0
	}
	return memKey{
		root:  root,
		off:   off + int64(ins.Off),
		op:    ins.Op,
		cls:   ins.Cls,
		exact: exact,
	}, true
}

func (a *memoryAlias) storeLoc(ins *ir.Instruction) (string, int64, int, bool) {
	root, off, ok := a.locate(ins.Arg[1])
	if !ok {
		return "", 0, 0, false
	}
	return root, off + int64(ins.Off), storeWidth(ins.Op), true
}

func storeWidth(op ir.Opcode) int {
	switch op {
	case ir.Ostoreb:
		return 1
	case ir.Ostoreh:
		return 2
	case ir.Ostorew, ir.Ostores:
		return 4
	case ir.Ostorel, ir.Ostored:
		return 8
	}
	return 0
}

func loadWidth(op ir.Opcode, cls ir.Class) int {
	switch op {
	case ir.Oloadsb, ir.Oloadub:
		return 1
	case ir.Oloadsh, ir.Oloaduh:
		return 2
	case ir.Oloadsw, ir.Oloaduw:
		return 4
	case ir.Oload:
		if cls == ir.Kw || cls == ir.Ks {
			return 4
		}
		if cls == ir.Kl || cls == ir.Kd {
			return 8
		}
	}
	return 0
}

func rangesOverlap(aOff int64, aWidth int, bOff int64, bWidth int) bool {
	if aWidth <= 0 || bWidth <= 0 {
		return true
	}
	return aOff < bOff+int64(bWidth) && bOff < aOff+int64(aWidth)
}

func cloneMem(src map[memKey]ir.Ref) map[memKey]ir.Ref {
	dst := make(map[memKey]ir.Ref, len(src))
	for key, val := range src {
		dst[key] = val
	}
	return dst
}

func intersectMem(a, b map[memKey]ir.Ref) map[memKey]ir.Ref {
	dst := make(map[memKey]ir.Ref)
	for key, val := range a {
		if other, ok := b[key]; ok && other == val {
			dst[key] = val
		}
	}
	return dst
}

func memEqual(a, b map[memKey]ir.Ref) bool {
	if len(a) != len(b) {
		return false
	}
	for key, val := range a {
		if other, ok := b[key]; !ok || other != val {
			return false
		}
	}
	return true
}

// memoryIn computes must-available load results at block entry. An entry is
// carried across an edge only when the same canonical result is available
// from every predecessor. This makes the result safe across control-flow
// joins while preserving the alias rules used by block-local memory GVN.
func (a *memoryAlias) memoryIn(f *ir.Function) map[*ir.Block]map[memKey]ir.Ref {
	out := make(map[*ir.Block]map[memKey]ir.Ref, len(f.Blocks))
	in := make(map[*ir.Block]map[memKey]ir.Ref, len(f.Blocks))
	for _, b := range f.Blocks {
		out[b] = make(map[memKey]ir.Ref)
		in[b] = make(map[memKey]ir.Ref)
	}

	changed := true
	for changed {
		changed = false
		for _, b := range f.Blocks {
			var entry map[memKey]ir.Ref
			if b == f.Start || len(b.Pred) == 0 {
				entry = make(map[memKey]ir.Ref)
			} else {
				entry = cloneMem(out[b.Pred[0]])
				for _, pred := range b.Pred[1:] {
					entry = intersectMem(entry, out[pred])
				}
			}
			in[b] = entry
			next := a.simulateMemory(b, entry)
			if !memEqual(next, out[b]) {
				out[b] = next
				changed = true
			}
		}
	}
	return in
}

func (a *memoryAlias) simulateMemory(b *ir.Block, entry map[memKey]ir.Ref) map[memKey]ir.Ref {
	mem := cloneMem(entry)
	for i := range b.Ins {
		ins := &b.Ins[i]
		if clobbersAllMemory(ins.Op) {
			clobberAll(mem)
		}
		if isStore(ins.Op) {
			if root, off, width, ok := a.storeLoc(ins); ok {
				a.clobberStore(mem, root, off, width)
			} else {
				clobberAll(mem)
			}
		}
		if isMemoryRead(ins.Op) {
			if key, ok := a.loadKey(ins); ok {
				if _, exists := mem[key]; !exists {
					mem[key] = ins.To
				}
			}
		}
	}
	return mem
}

func clobberAll(mem map[memKey]ir.Ref) {
	for key := range mem {
		delete(mem, key)
	}
}

func rootKind(root string) string {
	if i := strings.IndexByte(root, ':'); i >= 0 {
		return root[:i]
	}
	return root
}

func (a *memoryAlias) isLocalRoot(root string) bool {
	switch rootKind(root) {
	case "frame", "slot":
		return true
	case "alloc":
		id, ok := allocRootID(root)
		return ok && int(id) < len(a.localAllocs) && a.localAllocs[id]
	default:
		return false
	}
}

// exactRootsMayAlias reports whether two exact roots can name the same
// location. Distinct local allocations, frame slots, and symbols are disjoint.
// Pointer parameters are treated as may-alias with every non-local root.
func (a *memoryAlias) exactRootsMayAlias(r1, r2 string) bool {
	if r1 == r2 {
		return true
	}
	if a.isLocalRoot(r1) || a.isLocalRoot(r2) {
		return false
	}
	k1, k2 := rootKind(r1), rootKind(r2)
	if k1 == "sym" && k2 == "sym" {
		return false
	}
	return true
}

func (a *memoryAlias) clobberStore(mem map[memKey]ir.Ref, root string, off int64, width int) {
	localStore := a.isLocalRoot(root)
	for key := range mem {
		if !key.exact {
			// A store through a non-escaping local allocation cannot affect
			// memory reached through an unknown pointer.
			if !localStore {
				delete(mem, key)
			}
			continue
		}
		if !a.exactRootsMayAlias(key.root, root) {
			continue
		}
		if rangesOverlap(key.off, loadWidth(key.op, key.cls), off, width) {
			delete(mem, key)
		}
	}
}

func isStore(op ir.Opcode) bool {
	switch op {
	case ir.Ostoreb, ir.Ostoreh, ir.Ostorew, ir.Ostorel, ir.Ostores, ir.Ostored:
		return true
	}
	return false
}

func clobbersAllMemory(op ir.Opcode) bool {
	switch op {
	case ir.Ocall, ir.Oblit, ir.Otlsaddr, ir.Ovastart, ir.Ovaarg:
		return true
	}
	return false
}
