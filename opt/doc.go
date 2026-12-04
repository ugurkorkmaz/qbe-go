// Package opt contains small, mostly SSA-friendly optimization passes.
//
// Current passes include:
//
//	DCE                 // remove instructions whose results are unused
//	PhiElim             // replace phi nodes with copies on CFG edges
//	GVN                 // value numbering over the dominator tree
//	SCCP                // sparse conditional constant propagation
//	CopyProp            // propagate copy chains
//	SplitBlockLocalDefs // give block-local repeated definitions fresh names
//	LowerBlits          // expand small non-overlapping blits
//	FoldConstantMemory  // fold loads from known local-allocation bytes
//	PromoteAllocs       // replace non-escaping allocations with SSA values
//	Fold                // constant folding helpers
//
// DCE expects b.In/b.Out liveness to describe the current temporaries.
// analysis.SSA and analysis.Prepare both leave the function in that state.
package opt
