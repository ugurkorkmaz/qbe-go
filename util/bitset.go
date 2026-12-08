package util

import "math/bits"

// BitSet is a fixed-size set of bit indexes, packed into 64-bit words.
// It is used for liveness/dominance/reachability sets.
//
// Out-of-range Set/Clear/Has calls are ignored or return false. This is
// convenient when analysis sets were allocated before new temporaries were
// created.
type BitSet struct {
	Words []uint64 // packed 64-bit words
	Size  uint32   // number of addressable bits
}

// NewBitSet creates a set that can hold size bits.
func NewBitSet(size uint32) BitSet {
	nwords := (size + 63) / 64
	return BitSet{
		Words: make([]uint64, nwords),
		Size:  size,
	}
}

// Set sets the i-th bit to 1.
func (b *BitSet) Set(i uint32) {
	if i >= b.Size {
		return
	}
	b.Words[i/64] |= 1 << (i % 64)
}

// Clear sets the i-th bit to 0.
func (b *BitSet) Clear(i uint32) {
	if i >= b.Size {
		return
	}
	b.Words[i/64] &^= 1 << (i % 64)
}

// Has returns true if the i-th bit is 1.
func (b *BitSet) Has(i uint32) bool {
	if i >= b.Size {
		return false
	}
	return (b.Words[i/64] & (1 << (i % 64))) != 0
}

// Reset clears all bits.
func (b *BitSet) Reset() {
	for i := range b.Words {
		b.Words[i] = 0
	}
}

// Union performs bitwise OR (b |= other) and reports whether b changed.
// The caller must ensure other has at least as many words as b.
func (b *BitSet) Union(other BitSet) bool {
	changed := false
	for i := range b.Words {
		old := b.Words[i]
		b.Words[i] |= other.Words[i]
		if b.Words[i] != old {
			changed = true
		}
	}
	return changed
}

// Intersect performs bitwise AND (b &= other) and reports whether b changed.
func (b *BitSet) Intersect(other BitSet) bool {
	changed := false
	for i := range b.Words {
		old := b.Words[i]
		b.Words[i] &= other.Words[i]
		if b.Words[i] != old {
			changed = true
		}
	}
	return changed
}

// Diff performs bitwise subtraction: b &= ^other.
func (b *BitSet) Diff(other BitSet) bool {
	changed := false
	for i := range b.Words {
		old := b.Words[i]
		b.Words[i] &^= other.Words[i]
		if b.Words[i] != old {
			changed = true
		}
	}
	return changed
}

// Copy copies bits from other.
func (b *BitSet) Copy(other BitSet) {
	copy(b.Words, other.Words)
}

// Count returns the number of set bits.
func (b *BitSet) Count() (n uint32) {
	for _, w := range b.Words {
		n += uint32(bits.OnesCount64(w))
	}
	return n
}

// Equal returns true if both sets have the same bits set.
func (b *BitSet) Equal(other BitSet) bool {
	if len(b.Words) != len(other.Words) {
		return false
	}
	for i := range b.Words {
		if b.Words[i] != other.Words[i] {
			return false
		}
	}
	return true
}
