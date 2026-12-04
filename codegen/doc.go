// Package codegen handles register allocation and stack spilling.
//
// The shared backend pipeline lives in package pipeline. Its codegen stages
// are:
//
//	codegen.Spill(f, target)
//	target.ABI0(f)
//	codegen.NewRegAllocator(f, target).Allocate()
//
// Spill runs before ABI lowering because it rewrites high-level temporaries.
// ABI lowering then maps arguments and return values to physical registers
// and frame locations.
package codegen
