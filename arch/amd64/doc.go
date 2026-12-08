// Package amd64 implements the Linux/System V AMD64 target.
//
// It covers scalar, aggregate, variadic, environment, TLS, dynamic stack
// allocation, blit, cast, and conversion operations. Generated code is
// position-independent and supports PIE executables and startup-loaded shared
// libraries. Windows and general-dynamic TLS are outside this target.
package amd64
