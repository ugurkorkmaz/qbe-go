// Package builder provides a small fluent API for creating IR by hand.
//
// Example:
//
//	b := builder.NewBuilder("add")
//	b.Block("start")
//	a := b.Param(ir.Kw, "a")
//	c := b.Param(ir.Kw, "b")
//	b.Ret(ir.Kw, b.Add(ir.Kw, a, c))
//	f := b.Build()
//
// Build only computes the initial block order and predecessor lists. Run
// analysis.SSA (for normal hand-built IR) or analysis.Prepare (for IR that
// already contains explicit phi nodes) before optimization or code generation.
package builder
