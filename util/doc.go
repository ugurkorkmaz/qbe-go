// Package util contains small shared helpers.
//
// BitSet is a fixed-size set of uint32 indexes. The data-flow passes use it
// for liveness and reachability sets. Bit indexes outside Size are ignored
// rather than panicking, which keeps analyses safe for newly created temps
// whose liveness sets were allocated earlier.
package util
