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
		width    int
		valueCls ir.Class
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

				// Drop facts invalidated by this store. If the new store
				// completely covers an unobserved earlier store to the same
				// root, that earlier store is dead.
				for k, old := range stores {
					if !alias.exactRootsMayAlias(k.root, root) ||
						!rangesOverlap(k.off, k.width, off, width) {
						continue
					}
					if !old.observed && k.root == root &&
						k.off >= off && k.off+int64(k.width) <= off+int64(width) {
						old.ins.Op = ir.Onop
						old.ins.Arg = [3]ir.Ref{ir.Undef, ir.Undef, ir.Undef}
					}
					delete(stores, k)
				}
				stores[key] = storeInfo{
					ins:      ins,
					value:    ins.Arg[0],
					width:    width,
					valueCls: storeValueClass(f, ins),
				}
				continue
			}

			if !isMemoryRead(ins.Op) {
				continue
			}
			root, off, ok := alias.locate(ins.Arg[0])
			if !ok {
				// An unknown load may observe any remembered store.
				for k, st := range stores {
					st.observed = true
					stores[k] = st
				}
				continue
			}
			off += int64(ins.Off)
			width := loadWidth(ins.Op, ins.Cls)

			// A load makes any overlapping store observable, preventing
			// dead-store elimination across the read.
			for k, st := range stores {
				if alias.exactRootsMayAlias(k.root, root) &&
					rangesOverlap(k.off, k.width, off, width) {
					st.observed = true
					stores[k] = st
				}
			}

			key := storeKey{root, off, width}
			if st, exists := stores[key]; exists && loadMatchesStore(ins, st.width, st.valueCls) {
				ins.Op = ir.Ocopy
				ins.Cls = st.valueCls
				ins.Arg = [3]ir.Ref{st.value, ir.Undef, ir.Undef}
				ins.Off = 0
				st.observed = true
				stores[key] = st
			}
		}
	}
}

func storeValueClass(f *ir.Function, ins *ir.Instruction) ir.Class {
	if ins.Arg[0].IsTmp() {
		cls := f.Temps[ins.Arg[0].Val].Cls
		if cls != ir.Kx {
			return cls
		}
	}
	return storeClass(ins.Op)
}

// loadMatchesStore reports whether forwarding the stored value preserves the
// load's exact result bits. Sign/zero-extending byte and halfword loads are
// deliberately excluded.
func loadMatchesStore(ins *ir.Instruction, storedWidth int, storedCls ir.Class) bool {
	switch ins.Op {
	case ir.Oload:
		return loadWidth(ins.Op, ins.Cls) == storedWidth && ins.Cls == storedCls
	case ir.Oloaduw, ir.Oloadsw:
		return storedWidth == 4 && storedCls == ir.Kw && ins.Cls == ir.Kw
	default:
		return false
	}
}
