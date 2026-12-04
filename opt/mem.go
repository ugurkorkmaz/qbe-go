package opt

import (
	"fmt"

	"github.com/ugurkorkmaz/qbe-go/ir"
)

// memoryAlias canonicalizes simple address expressions. It is deliberately
// conservative: any address whose base cannot be traced to an allocation,
// symbol, frame location, or argument is reported as unknown. An unknown
// store invalidates every remembered load.
type memoryAlias struct {
	f    *ir.Function
	defs map[uint32]ir.Instruction
}

func newMemoryAlias(f *ir.Function) *memoryAlias {
	defs := make(map[uint32]ir.Instruction, f.NTmp)
	for _, b := range f.Blocks {
		for i := range b.Ins {
			ins := b.Ins[i]
			if ins.To.IsTmp() {
				defs[ins.To.Val] = ins
			}
		}
	}
	return &memoryAlias{f: f, defs: defs}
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
		def, ok := a.defs[r.Val]
		if !ok {
			return "", 0, false
		}
		switch def.Op {
		case ir.Oalloc4, ir.Oalloc8, ir.Oalloc16:
			return fmt.Sprintf("alloc:%d", r.Val), 0, true
		case ir.Ocopy:
			return a.locateDepth(def.Arg[0], depth+1)
		case ir.Oadd:
			if off, ok := a.constInt(def.Arg[1]); ok {
				base, baseOff, ok := a.locateDepth(def.Arg[0], depth+1)
				return base, baseOff + off, ok
			}
			if off, ok := a.constInt(def.Arg[0]); ok {
				base, baseOff, ok := a.locateDepth(def.Arg[1], depth+1)
				return base, baseOff + off, ok
			}
		case ir.Osub:
			if off, ok := a.constInt(def.Arg[1]); ok {
				base, baseOff, ok := a.locateDepth(def.Arg[0], depth+1)
				return base, baseOff - off, ok
			}
		case ir.Otlsaddr:
			if def.Arg[0].Kind == ir.RSym {
				return fmt.Sprintf("tls:%d", def.Arg[0].Val), 0, true
			}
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

func (a *memoryAlias) storeRoot(ins *ir.Instruction) (string, bool) {
	root, _, ok := a.locate(ins.Arg[1])
	return root, ok
}

func clobberAll(mem map[memKey]ir.Ref) {
	for key := range mem {
		delete(mem, key)
	}
}

func clobberRoot(mem map[memKey]ir.Ref, root string) {
	for key := range mem {
		if key.root == root || !key.exact {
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
