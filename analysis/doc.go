// Package analysis contains control-flow and data-flow analyses.
//
// The main entry points are:
//
//	SSA(f)       // for non-SSA builder IR: insert phis and rename temps
//	Prepare(f)   // for already-SSA parser IR: rebuild CFG/liveness only
//
// The package also provides dominator trees, dominance frontiers, liveness,
// loop depths, and a small SSA verifier.
//
// Example (already-SSA input from the text parser):
//
//	analysis.Prepare(f)
//	opt.DCE(f)
package analysis
