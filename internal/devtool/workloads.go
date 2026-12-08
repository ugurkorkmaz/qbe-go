package devtool

// DefaultTimeWorkloads is the representative compile-time comparison set.
var DefaultTimeWorkloads = []string{
	"sum", "mandel", "collatz", "spill1", "load2", "vararg2",
	"queen", "strspn", "tls", "ifc", "_bf99", "_bfmandel",
}

// DefaultRuntimeWorkloads is the quick output/runtime comparison set.
var DefaultRuntimeWorkloads = []string{
	"queen", "mandel", "collatz", "vararg2", "tls", "_bf99", "_bfmandel",
}
