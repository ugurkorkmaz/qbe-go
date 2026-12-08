# Targets and ABI

QBE-Go has three production targets. ARM64 shares one backend between Mach-O
and ELF output; AMD64 is a separate System V backend.

| Target | CLI name | Object format | ABI | Status |
|---|---|---|---|---|
| macOS ARM64 | `arm64_apple` | Mach-O | Apple ARM64 | **Primary** |
| Linux ARM64 | `arm64` | ELF | AAPCS64 | **Supported** |
| Linux AMD64 | `amd64`, `amd64_sysv` | ELF | System V AMD64 | **Supported** |

The default target is chosen from the host: `arm64_apple` on macOS ARM64,
`arm64` on Linux ARM64, and `amd64` on Linux x86-64. Use `-t` to select one
explicitly or `-targets` to list them.

## Coverage

The ARM64 backend covers:

- Scalar integer, float, and double values.
- AAPCS64 scalar argument passing and returns.
- Aggregates: small GPR/FPR values, HFAs in FPRs, large values by reference,
  `sret`, and stack-passed aggregates.
- Variadic calls and variadic function definitions using Apple's stack-based
  `va_list` and the standard AAPCS64 register/stack `va_list`.
- `env` arguments through `x9`.
- Mach-O TLS descriptors and ELF initial-exec thread-local storage.
- Position-independent addressing for PIE executables and startup-loaded
  shared libraries on both ARM64 object formats.
- Constant-size and dynamic `alloc`.

The AMD64 backend covers:

- Scalar integer and floating-point values.
- System V aggregate classification, including register and memory classes.
- `sret` returns, variadic functions, and `env`.
- Initial-exec TLS, PIE/shared-library data addressing, and dynamic stack
  allocation.
- `blit`, casts, conversions, and the upstream corpus.

## ARM64 calling convention

### Scalars

- Integer and pointer arguments use `x0`–`x7`, then stack slots.
- Floating-point arguments use `v0`–`v7`, then stack slots.
- Scalar returns use `x0` for integers and `v0` for floats/doubles.
- Stack arguments follow AAPCS64 alignment and slot rules.

### Aggregates

- Small aggregates are classified and passed in GPRs.
- Homogeneous floating-point aggregates (HFAs) are passed in FPRs.
- Large aggregates are passed by reference.
- Large aggregate returns use the `sret` pointer in `x8`.
- Aggregates that overflow the register budget are passed on the stack.
- By-value aggregate parameters and arguments may use frame blobs so the
  callee receives a stable address.

### Variadics

Variadic calls and definitions use the platform `va_list` layout:

- Apple ARM64 uses Apple's stack-based `va_list` convention.
- Linux ARM64 uses the standard AAPCS64 register/stack `va_list`.
- `vastart` and `vaarg` are lowered to the appropriate target sequence.

## AMD64 System V

The AMD64 target implements the System V ABI used by Linux:

- Integer arguments use `rdi`, `rsi`, `rdx`, `rcx`, `r8`, `r9`, then the stack.
- Floating-point arguments use `xmm0`–`xmm7`, then the stack.
- Return values use `rax`/`rdx` and `xmm0`/`xmm1` as required.
- Aggregates are classified into INTEGER and SSE eightbytes. Small aggregates
  use registers; larger or unaligned aggregates use memory.
- Aggregate returns use `sret` where the ABI requires it.
- Variadic calls set `al` to the number of vector registers used.
- Generated code is position-independent and supports PIE executables and
  startup-loaded shared libraries.
- TLS uses the initial-exec model with `@gottpoff` and the thread pointer.
- Windows, general-dynamic TLS, and `dlopen`-style plugin TLS are outside this
  target.

## TLS

`thread data` definitions and `thread $symbol` references are supported:

- Mach-O uses TLS descriptors and `__tlv_bootstrap`.
- ELF ARM64 uses initial-exec sequences.
- AMD64 uses the initial-exec model.

This is sufficient for executables and shared libraries loaded at process
startup. General-dynamic TLS, which is required for thread-local storage in
libraries loaded later with `dlopen`, is not implemented. C QBE 1.3 also uses
local-exec/initial-exec models rather than general-dynamic TLS.

## Debug line information

The CLI can attach source line directives to generated assembly:

```sh
./qbe-go -g -o out.s input.ssa
```

This emits `.file`/`.loc` directives so the platform assembler can produce a
DWARF line table. The table maps original `.ssa` instructions to generated
instructions; instructions introduced by lowering have no source line. `-g`
works on ARM64 and AMD64.

QBE `dbgfile` and `dbgloc` directives are parsed into the IR and preserved, so
frontends can supply their own source locations.

For pipeline debugging, use `-dump-ir` to print QBE-like IR after every stage to
stderr:

```sh
./qbe-go -dump-ir -o out.s input.ssa 2> pipeline.ir
```

## ABI conformance tests

In addition to the upstream ABI corpus, `test/abi/` contains generated calls
for ten integer arguments, mixed integer/floating arguments, and mixed
register/stack arguments. These tests guard against register liveness bugs
around ABI parameter copies.

The corpus includes C drivers for ABI tests, so the calling convention is
validated against code compiled by the platform C compiler (clang on macOS,
GCC on Linux), not only against QBE-Go's own output.
