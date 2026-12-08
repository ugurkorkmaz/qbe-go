# Architecture

QBE-Go is organized as a small compiler pipeline around a shared IR. The CLI,
tests, benchmarks, and language frontends all use the same orchestration code in
`pipeline`, so there is one implementation of the pass order.

## Pipeline

```text
                .ssa text
                    │
                 parser
                    │
              ir.Function
                    │
     analysis.Prepare(f)       (parsed input, already SSA)
     analysis.SSA(f)           (builder input, construct SSA)
                    │
            target.Simplify    (target peepholes + address folding)
                    │
                opt.SCCP       (constant propagation)
                    │
                opt.GVN        (pure expressions + available loads)
                    │
             opt.MemoryOpt     (store forwarding + DSE)
                    │
                opt.DCE
                    │
              opt.CopyProp     (before phi elimination)
                    │
              opt.PhiElim
                    │
        codegen.Spill(f, target)
                    │
             target.ABI0(f)    (ABI lowering)
                    │
   codegen.NewRegAllocator(...).Allocate()
                    │
         target.Emit(f, globals)
                    │
                  .s file
```

The CLI calls `pipeline.CompileSSA`. The same package is used by the test
harness, benchmarks, and frontends.

## Stage responsibilities

| Stage | What it does |
|---|---|
| `parser` | Parses QBE text into functions, data objects, types, blocks, phis, and instructions. Parse errors are recoverable through `Parser.Err()`. |
| `analysis.Prepare` | Rebuilds CFG predecessors, RPO, dominators, dominance frontiers, liveness, and use/def information for already-SSA parser input. It does not rename temporaries. |
| `analysis.SSA` | Constructs SSA for builder-created or other non-SSA IR: inserts phis, renames temporaries, and recomputes liveness. |
| `opt.SplitBlockLocalDefs` | Gives repeated block-local definitions fresh names so later memory passes can treat them as SSA. |
| `target.Simplify` | Target-specific peepholes, including `madd`/`msub` fusion, integer identities, and folding `add base, constant` into a single load/store offset. |
| `opt.SCCP` | Sparse constant propagation, constant branch folding, and unreachable-block removal. |
| `opt.LowerBlits` | Expands small constant-size, non-overlapping `blit`s into loads/stores. |
| `opt.FoldConstantMemory` | Propagates known bytes through non-escaping local allocations and folds covered loads. |
| `opt.GVN` | Scoped value numbering over the dominator tree for pure expressions, plus available-load dataflow across CFG joins using conservative alias roots. |
| `opt.MemoryOpt` | Store-to-load forwarding and dead-store elimination with parameter and local-allocation alias classes. |
| `opt.PromoteAllocs` | Replaces non-escaping scalar/field allocations with SSA values and removes dead local stores. |
| `opt.DCE` | Iterative dead-code elimination for pure, unused results. |
| `opt.CopyProp` | Collapses single-definition copy chains and redundant phis. It runs before `PhiElim`. |
| `opt.PhiElim` | Replaces phi nodes with parallel copies on CFG edges, creating critical-edge blocks when necessary. |
| `codegen.Spill` | Rewrites high-pressure temporaries to frame slots using loop-depth-aware costs. |
| `target.ABI0` | Lowers parameters, calls, returns, aggregates, variadics, `env`, and TLS to the target calling convention. |
| `codegen.RegAllocator` | Builds a global interference graph, coalesces copy-related live ranges, and colors temporaries into physical registers. |
| `opt.SimplifyCFG` | Removes empty jump blocks and merges fallthrough blocks after allocation, improving branch layout. |
| `target.Emit` | Emits target instructions, frame prologue/epilogue, data, and symbol references. |

## Pipeline contract

The order matters:

- Use `analysis.Prepare` for parsed `.ssa` input, because it already has explicit
  SSA values and phis.
- Use `analysis.SSA` for IR built manually through `builder.Builder`.
- Non-SSA input first gets block-local repeated definitions split into fresh
  names. Phi-free input that still has cross-block redefinitions is converted
  with full SSA construction. Input that already contains phis keeps the
  partial path and skips the SSA-dependent memory passes.
- Blit lowering and constant-memory folding run before GVN so the resulting
  loads/stores can participate in normal value numbering.
- Run `CopyProp` **before** `PhiElim`; phi elimination creates parallel copies
  whose semantics a global copy map cannot safely rewrite. `PhiElim` itself
  emits direct copies for independent sources and snapshots only for swaps or
  cycles.
- Run `Spill` before `ABI0`, because spilling rewrites high-level temporaries.
- Run `ABI0` before register allocation, because ABI lowering introduces
  physical-register moves and frame locations. The allocator models those
  physical registers as precolored live ranges.
- The pipeline verifies structural IR after every stage and runs the stricter
  SSA checks at preparation, allocation promotion, and before lowering. Set
  `pipeline.Options{DisableVerification: true}` only when profiling the
  compiler itself.

If you embed QBE-Go, keep this order unless you have a specific reason to
replace a stage.

## Optimization passes

| Pass | Default? | Purpose |
|---|---|---|
| `opt.SplitBlockLocalDefs` | Yes | Normalize block-local repeated definitions so SSA-only memory passes can run on common non-SSA input. |
| `target.Simplify` | Yes | Target peepholes, including `madd`/`msub` fusion and address folding. |
| `opt.LowerBlits` | Yes | Expand small constant-size, non-overlapping `blit`s into load/store pairs. |
| `opt.FoldConstantMemory` | Yes | Track known bytes in non-escaping local allocations and fold covered loads to constants. |
| `opt.GVN` | Yes | Value numbering over the dominator tree for pure expressions, plus cross-block available-load CSE with alias classes. |
| `opt.MemoryOpt` | Yes | Store-to-load forwarding and dead-store elimination with parameter and local-allocation alias classes. |
| `opt.PromoteAllocs` | Yes | Replace non-escaping allocations with SSA values; remove dead local stores. |
| `opt.DCE` | Yes | Remove pure instructions whose results are unused. |
| `opt.CopyProp` | Yes | Collapse single-definition copy chains and redundant phis. Must run before `PhiElim`. |
| `opt.PhiElim` | Yes | Replace phis with copies on CFG edges, using direct copies for independent sources and snapshots for swaps/cycles. Self-assignments are dropped. |
| `opt.SCCP` | Yes | Sparse constant propagation for integer operations, copies, and comparisons, plus constant branch folding and unreachable-block removal. |
| `opt.Fold` | Helper | Constant-folding helpers used by optimization code. |

### Why the optimizer is conservative

QBE-Go does not yet have a full points-to analysis. As a result:

- Load/store forwarding is a must-analysis over exact roots. Pointer parameters
  are may-alias with each other and non-local roots; distinct local
  allocations, frame locations, and symbols are disjoint.
- Calls, `blit`, and TLS access still clobber all remembered memory facts.
- Copy propagation only substitutes values with a single definition (or
  constants), so cross-block non-SSA input remains correct.
- Copy propagation runs before phi elimination, where parallel-copy semantics
  are not yet present.

These restrictions favor correctness and predictable code generation over
aggressive optimization. They are intentional extension points, not hidden
assumptions.

## Code generation

### Spilling

Before register allocation, `codegen.Spill` rewrites values that exceed the
target's safe register budget into frame slots.

- Spill choices use loop depth and use/def cost, so hot loop values are kept in
  registers where possible.
- Spill slots are reused when live ranges do not interfere, reducing frame size.
- Reloads are cached within a block until a call or redefinition, avoiding
  repeated loads of the same slot.
- Values live across calls or TLS lookups stay in callee-saved registers when
  they fit. Only the excess over the 10-GPR / 8-FPR callee-saved budget is
  spilled.
- The allocator's safe limits are currently **22 GPRs** and **28 FPRs**.
- Boundary pressure compares `In` and `Out` separately instead of summing them.
  Loop headers often have disjoint loop-carried inputs and next values, and the
  instruction-level limit still catches real peaks inside a block.
- Spill code handles large frame offsets, jump arguments, and pressure at block
  boundaries.

### Register allocation

`codegen.RegAllocator` is a global interference-graph allocator:

- Liveness is computed over the whole CFG, so a value has one color for its
  complete live range instead of a block-local hint per boundary.
- Copy-related temporaries are coalesced before coloring when their live ranges
  do not interfere. This removes ABI move chains, snapshot copies, and
  loop-carried copies without consuming extra registers.
- Fixed ABI registers are modeled as precolored live ranges. Physical liveness
  covers incoming parameter registers, call argument registers up to the call,
  return registers, and TLS clobbering.
- Values live across calls or TLS lookups are restricted to callee-saved
  registers.
- Groups are colored with a DSATUR-style heuristic. Copy preferences and
  caller-saved registers are preferred when they are legal, reducing
  callee-save prologue/epilogue traffic.
- Self-copies left after coloring are removed. Callee-saved usage is collected
  from the rewritten IR so only registers that actually appear are saved.

### Emission

`arch/arm64` emits:

- Function prologues and epilogues with `x29`/`x30` frame handling.
- Block labels and comments identifying the original QBE block.
- ARM64 arithmetic, branches, loads/stores, calls, and aggregate moves.
- Mach-O and ELF global data and symbol references.
- Mach-O TLS descriptors and ELF initial-exec TLS sequences.

`arch/amd64` emits System V AMD64 assembly, including register/stack aggregate
classification, `sret`, variadics, PIE/shared-library addressing, and TLS. See
[`targets-and-abi.md`](targets-and-abi.md).

The emitter is deliberately conservative: unsupported opcodes produce an error
instead of a partially correct instruction sequence.

## Repository layout

| Path | Responsibility |
|---|---|
| `cmd/qbe-go/` | Production CLI and target selection. |
| `cmd/qbe-dev/` | Unified developer CLI: test, bench, example. |
| `internal/devtool/` | Developer CLI implementation and workload helpers. |
| `pipeline/` | Shared parse, optimize, lower, and emit orchestration. |
| `ir/` | IR definitions: functions, blocks, instructions, refs, types, data. |
| `builder/` | Fluent API for constructing IR. |
| `parser/` | QBE `.ssa` lexer and parser. |
| `analysis/` | CFG, RPO, dominators, dominance frontiers, liveness, loop depth, SSA construction, verification. |
| `opt/` | SCCP, GVN, DCE, copy propagation, phi elimination, and constant folding. |
| `codegen/` | Spilling and register allocation. |
| `arch/` | Target interface and architecture implementations. |
| `arch/arm64/` | ARM64 lowering, AAPCS64/Apple ABI, peepholes, and assembly emission. |
| `arch/amd64/` | Linux/System V AMD64 target. |
| `test/` | Upstream-derived `.ssa` corpus and safe test harness. |
| `test/cproc/` | Optional cproc-to-QBE integration suite. |
| `test/harec/` | Optional Hare-to-QBE integration suite. |
| `test/harness/` | Shared compile/assemble/run support for integration tests. |
| `test/semantic/` | Deterministic random programs with an expected-result oracle. |
| `test/differential/` | Optimized vs lowering-only pipeline comparisons. |
| `test/regalloc/` | High-register-pressure programs and spill tests. |
| `test/abi/` | Generated register/stack/mixed-class ABI conformance tests. |
| `test/frontends/` | Test-only language frontends and their shared harness. |
| `examples/` | Small demos, including the one-command hello program and a hand-written QBE HTTP server. |
| `bench/` | Compile-time benchmarks. |
| `util/` | Small shared utilities, including bitsets. |

### Package map

```text
ir  (core data model)
 ├── builder
 ├── parser
 ├── analysis
 ├── opt
 ├── codegen
 └── arch
       └── arch/arm64

pipeline  (shared pass order)
 ├── parser
 ├── analysis
 ├── opt
 ├── codegen
 └── arch
```

Most packages build on the core `ir` types. `pipeline` is the shared
orchestration layer used by the CLI, tests, benchmarks, and frontends. Library
users can replace any stage while keeping the rest of the pipeline intact.

## Adding a target

Implement the `arch.Target` interface and wire it into `cmd/qbe-go/main.go`.
The interface covers register configuration (`Registers`), register naming, ABI
lowering, function emission, and data emission. `arch/amd64` is the reference
for a second backend.
