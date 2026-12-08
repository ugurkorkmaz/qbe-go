// Package amd64 implements a scalar Linux/System V AMD64 target spike.
//
// It covers scalar integer and floating-point values, stack arguments,
// memory loads/stores, comparisons, branches, and direct calls. Aggregates, variadics, TLS,
// dynamic allocation, and blits are rejected explicitly; full QBE coverage is
// future work. Do not treat this package as production-ready yet.
package amd64
