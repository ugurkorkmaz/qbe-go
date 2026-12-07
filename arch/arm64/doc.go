// Package arm64 implements the ARM64 backend.
//
// Apple mode targets darwin/arm64 (arm64_apple); ELF mode targets Linux on
// ARM64 (arm64). Both cover scalar and aggregate AAPCS64 argument passing,
// HFA values, sret returns, stack arguments, variadic functions, QBE env
// arguments, TLS, and assembly/data emission.
//
// The normal lowering order is:
//
//	target.Simplify(f)   // target peepholes such as madd/msub
//	target.ABI0(f)       // assign registers and stack locations
//	target.Emit(f, globals)
package arm64
