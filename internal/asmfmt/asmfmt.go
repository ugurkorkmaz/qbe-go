// Package asmfmt formats assembler operands shared by the target emitters.
package asmfmt

import (
	"fmt"
	"strings"
)

// QuoteString formats raw string bytes as an assembler string literal.
// Non-printable bytes use three-digit octal escapes so they cannot run into
// following digits, which is important for data strings produced by C
// frontends such as cproc.
func QuoteString(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' || c == '"':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c >= 0x20 && c < 0x7f:
			b.WriteByte(c)
		default:
			b.WriteByte('\\')
			b.WriteByte('0' + (c>>6)&7)
			b.WriteByte('0' + (c>>3)&7)
			b.WriteByte('0' + c&7)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// ELFSection formats an ELF .section directive. QBE section names are stored
// unquoted and may contain characters such as dots.
func ELFSection(name, flags string) string {
	s := ".section " + QuoteString(name)
	if flags != "" {
		s += "," + QuoteString(flags)
	}
	return s
}

// Align returns a .p2align directive for a byte alignment. Zero means QBE's
// default data alignment of eight bytes.
func Align(align uint64) string {
	return fmt.Sprintf(".p2align %d", AlignLog2(align))
}

// AlignLog2 returns the base-2 exponent for a byte alignment. Zero selects
// QBE's default data alignment of eight bytes.
func AlignLog2(align uint64) int {
	if align == 0 {
		align = 8
	}
	log := 0
	for uint64(1)<<log < align {
		log++
	}
	return log
}

// FileDirective formats a DWARF .file directive.
func FileDirective(id uint32, path string) string {
	return fmt.Sprintf(".file %d %s", id, QuoteString(path))
}

// LocDirective formats a DWARF .loc directive. A zero column is omitted, as
// in QBE's own debug emission.
func LocDirective(file, line, column uint32) string {
	if column == 0 {
		return fmt.Sprintf(".loc %d %d", file, line)
	}
	return fmt.Sprintf(".loc %d %d %d", file, line, column)
}
