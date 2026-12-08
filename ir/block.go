package ir

import "github.com/ugurkorkmaz/qbe-go/util"

// Block is one node in the control-flow graph.
//
// A block contains phis, straight-line instructions, and exactly one
// terminator (Jmp). S1/S2 are the true/false successors for a conditional
// jump; a normal jump uses only S1. Ret terminators have no successors.
type Block struct {
	Name string        // source-level label without the leading @
	Phis []*Phi        // phi nodes at block entry, in source order
	Ins  []Instruction // straight-line instructions
	Jmp  Jump          // block terminator

	// Successors and predecessors. FillPreds rebuilds Pred from S1/S2.
	S1   *Block   // true successor, or the only successor for a jump
	S2   *Block   // false successor for a conditional branch
	Pred []*Block // predecessor blocks, rebuilt by FillPreds

	// Id is the reverse-postorder number assigned by FillRPO. Loop is a
	// rough nesting weight used to bias spill costs. Visit is scratch space
	// for graph walks.
	Id    uint32 // reverse-postorder number
	Loop  uint32 // approximate loop nesting depth
	Visit uint32 // scratch marker for graph traversals

	// Dominance information.
	Idom  *Block   // immediate dominator
	Dom   *Block   // first child in the dominator tree
	DLink *Block   // next sibling in the dominator tree
	Fron  []*Block // dominance frontier

	// Liveness sets, indexed by temporary ID.
	In   util.BitSet // values live at block entry
	Out  util.BitSet // values live at block exit
	Gen  util.BitSet // values used before being defined in the block
	Kill util.BitSet // values defined in the block
}

// NewBlock creates an empty block with the given source-level name.
func NewBlock(name string) *Block {
	return &Block{Name: name}
}
