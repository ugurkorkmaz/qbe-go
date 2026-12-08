package devtool

// DefaultNormalWorkloads is the normal-SSA compile-time comparison set.
var DefaultNormalWorkloads = []string{
	"sum", "mandel", "collatz", "spill1", "load2", "vararg2",
	"queen", "strspn", "tls", "ifc",
}

// DefaultBFWorkloads is the large legacy non-SSA compile-time comparison set.
var DefaultBFWorkloads = []string{"_bf99", "_bfmandel"}

// DefaultTimeWorkloads is the representative compile-time comparison set.
var DefaultTimeWorkloads = append(append([]string{}, DefaultNormalWorkloads...), DefaultBFWorkloads...)

// DefaultRuntimeWorkloads is the quick output/runtime comparison set.
var DefaultRuntimeWorkloads = []string{
	"queen", "mandel", "collatz", "vararg2", "tls", "_bf99", "_bfmandel",
}
