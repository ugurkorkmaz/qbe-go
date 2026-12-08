package ir

// DataItem is one element inside a data definition.
//
// Examples:
//
//	{ b "hello", b 0 }  -> Type="b", String="hello", then Type="b", Value=0
//	{ w 42, l 7 }       -> word and long constants
//	{ l $other }        -> Type="l", Label="other"
type DataItem struct {
	Type     string // "b", "h", "w", "l", "s", "d", or "z" (zero bytes)
	Label    string // symbol reference, when non-empty
	Value    int64  // numeric value, or label offset
	String   string // raw bytes for a "b" string item
	IsString bool   // String is an actual (possibly empty) string item
}

// Data is a global data object such as a string or a global array.
type Data struct {
	Label        string     // source-level symbol name without $
	Exported     bool       // symbol is externally visible
	Thread       bool       // emit as thread-local storage (Mach-O TLS on Apple)
	Common       bool       // emit as a common symbol rather than initialized data
	Section      string     // explicit section name, or empty for the default
	SectionFlags string     // ELF section flags, when Section is set
	Align        uint64     // required byte alignment, or zero for the QBE default
	Items        []DataItem // contents in source order
}

// CommonSize returns the number of zero bytes in a common data definition.
// It reports false for initialized or non-byte-sized definitions, which QBE
// rejects as common symbols.
func (d *Data) CommonSize() (uint64, bool) {
	var size uint64
	for _, item := range d.Items {
		if item.Label != "" || item.IsString {
			return 0, false
		}
		switch item.Type {
		case "z":
			if item.Value < 0 {
				return 0, false
			}
			size += uint64(item.Value)
		case "b":
			if item.Value != 0 {
				return 0, false
			}
			size++
		case "h":
			if item.Value != 0 {
				return 0, false
			}
			size += 2
		case "w", "s":
			if item.Value != 0 {
				return 0, false
			}
			size += 4
		case "l", "d":
			if item.Value != 0 {
				return 0, false
			}
			size += 8
		default:
			return 0, false
		}
	}
	return size, true
}

// Program is a convenience container for a whole compilation unit.
// The CLI currently keeps functions and data separately in the parser.
type Program struct {
	Functions []*Function // functions in source order
	Data      []*Data     // global data objects in source order
	Globals   []string    // symbol table (index -> name)
}
