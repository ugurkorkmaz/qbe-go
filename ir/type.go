package ir

// Type describes an aggregate type such as a struct or fixed-size array.
//
// Size and Align are in bytes. Fields are stored in source order. A field can
// be a primitive, a nested type, or padding. Offset is filled by the parser
// layout pass and is relative to the start of the aggregate.
type Type struct {
	Name   string  // source-level type name
	Size   uint64  // total size in bytes
	Align  uint    // required alignment in bytes
	Fields []Field // fields in source order
	IsDark bool    // only size/alignment are known (an opaque QBE type)
}

// Field is one member of an aggregate type.
//
// For primitive fields, Type is Fb/Fh/Fw/Fl/Fs/Fd and Count is the array
// length. For nested types, Type is FTyp, Len is an index into
// Function.Types, and Count is the number of repetitions.
type Field struct {
	Type   FieldKind // primitive, nested aggregate, padding, or terminator
	Len    uint64    // count for primitives, type index for FTyp
	Count  uint64    // number of elements (at least 1)
	Offset uint64    // byte offset inside the aggregate
}

// FieldKind identifies the kind of an aggregate field.
type FieldKind uint8

const (
	Fb   FieldKind = iota // byte
	Fh                    // halfword (2 bytes)
	Fw                    // word (4 bytes)
	Fl                    // long (8 bytes)
	Fs                    // single-precision float
	Fd                    // double-precision float
	FTyp                  // nested aggregate type
	FPad                  // explicit padding
	FEnd                  // terminator (kept for compatibility)
)
