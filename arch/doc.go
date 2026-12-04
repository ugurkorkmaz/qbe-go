// Package arch defines the interface implemented by machine backends.
//
// A target knows its register numbering, ABI lowering, assembly emission,
// and data emission. The current supported implementation is arch/arm64
// with Apple mode enabled (darwin/arm64_apple).
package arch
