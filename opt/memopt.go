package opt

import (
	"github.com/ugurkorkmaz/qbe-go/analysis"
	"github.com/ugurkorkmaz/qbe-go/ir"
)

// MemoryOpt performs block-local store-to-load forwarding and dead-store
// elimination. It is conservative around calls, blits, TLS access, unknown
// addresses, and aliasing stores.
//
// The pass is limited to SSA functions: forwarding through a repeatedly
// defined temporary would otherwise be ambiguous.
func MemoryOpt(f *ir.Function) {
	if !analysis.IsSSA(f) {
		return
	}

	type storeKey struct {
		root  string
		off   int64
		width int
	}
	type storeInfo struct {
		ins      *ir.Instruction
		value    ir.Ref
		cls      ir.Class
		observed bool
	}

	alias := newMemoryAlias(f)
	for _, b := range f.Blocks {
		stores := make(map[storeKey]storeInfo)

		for i := range b.Ins {
			ins := &b.Ins[i]
			if ins.Op == ir.Onop {
				continue
			}
			if clobbersAllMemory(ins.Op) {
				stores = make(map[storeKey]storeInfo)
				continue
			}

			if isStore(ins.Op) {
				root, off, width, ok := alias.storeLoc(ins)
				if !ok {
					stores = make(map[storeKey]storeInfo)
					continue
				}
				key := storeKey{root, off, width}
				if old, exists := stores[key]; exists && !old.observed {
					old.ins.Op = ir.Onop
					old.ins.Arg = [3]ir.Ref{ir.Undef, ir.Undef, ir.Undef}
				}
				// Different offsets in the same root may overlap, so do not
				// carry facts across an aliasing store.
				for k := range stores {
					if k.root == root {
						delete(stores, k)
					}
				}
				stores[key] = storeInfo{ins: ins, value: ins.Arg[0], cls: ins.Cls}
				continue
			}

			if !isMemoryRead(ins.Op) {
				continue
			}
			root, off, ok := alias.locate(ins.Arg[0])
			if !ok {
				continue
			}
			off += int64(ins.Off)
			width := loadWidth(ins.Op, ins.Cls)

			// A load makes any overlapping store observable, preventing
			// dead-store elimination across the read.
			for k, st := range stores {
				if k.root == root && rangesOverlap(k.off, k.width, off, width) {
					st.observed = true
					stores[k] = st
				}
			}

			// Direct loads can consume a same-width, same-class store.
			if ins.Op != ir.Oload || width == 0 {
				continue
			}
			key := storeKey{root, off, width}
			if st, exists := stores[key]; exists && st.cls == ins.Cls {
				ins.Op = ir.Ocopy
				ins.Arg = [3]ir.Ref{st.value, ir.Undef, ir.Undef}
				ins.Off = 0
				st.observed = true
				stores[key] = st
			}
		}
	}
}
