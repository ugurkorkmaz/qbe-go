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
//
// Register allocation builds a global interference graph and coalesces
// copy-related live ranges before coloring. ABI registers are precolored from
// physical liveness, including call argument registers and TLS clobbers.
package codegen
