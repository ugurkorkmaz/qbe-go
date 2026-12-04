// Package codegen handles register allocation and stack spilling.
//
// The pipeline for the current ARM64 backend is:
//
//	analysis.Prepare(f)          // or analysis.SSA(f) for builder IR
//	opt.DCE(f)
//	opt.PhiElim(f)
//	codegen.Spill(f, target)
//	target.ABI0(f)
//	codegen.NewRegAllocator(f, target).Allocate()
//
// Spill runs before ABI lowering because it rewrites high-level temporaries.
// ABI lowering then maps arguments and return values to physical registers
// and frame locations.
package codegen
