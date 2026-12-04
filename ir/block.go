package ir

import "github.com/ugurkorkmaz/qbe-go/util"

// Block is one node in the control-flow graph.
//
// A block contains phis, straight-line instructions, and exactly one
// terminator (Jmp). S1/S2 are the true/false successors for a conditional
// jump; a normal jump uses only S1. Ret terminators have no successors.
type Block struct {
	Name string
	Phis []*Phi
	Ins  []Instruction
	Jmp  Jump

	// Successors and predecessors. FillPreds rebuilds Pred from S1/S2.
	S1   *Block
	S2   *Block
	Pred []*Block

	// Id is the reverse-postorder number assigned by FillRPO. Loop is a
	// rough nesting weight used to bias spill costs. Visit is scratch space
	// for graph walks.
	Id    uint32
	Loop  uint32
	Visit uint32

	// Dominance information.
	//   Idom = immediate dominator
	//   Dom/DLink = linked list of children in the dominator tree
	//   Fron = dominance frontier
	Idom  *Block
	Dom   *Block
	DLink *Block
	Fron  []*Block

	// Liveness sets, indexed by temporary ID.
	//   In  = live at block entry
	//   Out = live at block exit
	//   Gen = used before defined in the block
	//   Kill = defined in the block
	In   util.BitSet
	Out  util.BitSet
	Gen  util.BitSet
	Kill util.BitSet
}

// NewBlock creates an empty block with the given source-level name.
func NewBlock(name string) *Block {
	return &Block{Name: name}
}
