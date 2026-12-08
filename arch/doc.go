// Package arch defines the interface implemented by machine backends.
//
// A target knows its register configuration, ABI lowering, assembly emission,
// and data emission. Arch/arm64 provides both the Mach-O and ELF/AAPCS64
// implementations; the generic register allocator and spiller consume the
// masks, allocation order, and spill policies returned by Registers.
package arch
