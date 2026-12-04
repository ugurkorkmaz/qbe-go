// Package opt contains small, mostly SSA-friendly optimization passes.
//
// Current passes include:
//
//	DCE       // remove instructions whose results are unused
//	PhiElim   // replace phi nodes with parallel copies on CFG edges
//	GVN       // value numbering over the dominator tree
//	SCCP      // sparse conditional constant propagation (basic form)
//	CopyProp  // propagate copy chains
//	Fold      // constant folding helpers
//
// DCE expects b.In/b.Out liveness to describe the current temporaries.
// analysis.SSA and analysis.Prepare both leave the function in that state.
package opt
