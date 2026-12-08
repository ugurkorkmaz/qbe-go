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
	Label        string
	Exported     bool
	Thread       bool // emit as thread-local storage (Mach-O TLS on Apple)
	Section      string
	SectionFlags string
	Align        uint64 // required byte alignment, or zero for the QBE default
	Items        []DataItem
}

// Program is a convenience container for a whole compilation unit.
// The CLI currently keeps functions and data separately in the parser.
type Program struct {
	Functions []*Function
	Data      []*Data
	Globals   []string // symbol table (index -> name)
}
