// Package arm64 implements the ARM64 backend.
//
// Apple mode targets darwin/arm64 (arm64_apple); ELF mode targets Linux on
// ARM64 (arm64). Both cover scalar and aggregate AAPCS64 argument passing,
// HFA values, sret returns, stack arguments, variadic functions, QBE env
// arguments, TLS, and assembly/data emission. Address materialization is
// position-independent: local symbols use direct page relocations, while
// exported or external symbols go through the GOT so code works in PIE
// executables and startup-loaded shared libraries.
//
// The normal lowering order is:
//
//	target.Simplify(f)   // target peepholes such as madd/msub
//	target.ABI0(f)       // assign registers and stack locations
//	target.Emit(f, globals)
//
// Generic AAPCS64 classification lives in abi_class.go. Platform-specific
// variadic and object-format code lives in abi_vararg_apple.go,
// abi_vararg_elf.go, emit_macho.go, and emit_elf.go.
package arm64
