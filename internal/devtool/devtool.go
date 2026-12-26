// Package devtool implements the developer-facing workflows exposed by
// cmd/qbe-dev: corpus checks, C QBE comparisons, and example runs.
package devtool

import (
	"bytes"
	"debug/elf"
	"debug/macho"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const defaultIterations = 9

// Config is shared by all qbe-dev subcommands.
type Config struct {
	Root       string
	QbeGo      string
	QbeC       string
	CC         string
	Target     string
	CTarget    string
	Iterations int
	Underscore bool
	Verbose    bool

	tmp string
}

// NewConfig returns a configuration with host-appropriate target defaults.
func NewConfig() *Config {
	c := &Config{
		Root:       ".",
		QbeC:       "qbe",
		CC:         "cc",
		Iterations: defaultIterations,
	}
	if target, err := defaultTarget(); err == nil {
		c.Target = target
		c.CTarget = cTarget(target)
	}
	return c
}

// AddFlags registers the common developer-tool flags.
func (c *Config) AddFlags(fs *flag.FlagSet) {
	fs.StringVar(&c.Root, "root", c.Root, "repository root")
	fs.StringVar(&c.QbeC, "qbe", c.QbeC, "C QBE reference binary")
	fs.StringVar(&c.QbeGo, "qbe-go", c.QbeGo, "QBE-Go binary (default: build ./cmd/qbe-go)")
	fs.StringVar(&c.CC, "cc", c.CC, "C compiler")
	fs.StringVar(&c.Target, "target", c.Target, "QBE-Go target")
	fs.StringVar(&c.CTarget, "c-target", c.CTarget, "C QBE target")
	fs.IntVar(&c.Iterations, "iters", c.Iterations, "benchmark iterations")
	fs.BoolVar(&c.Underscore, "underscore", c.Underscore, "include _*.ssa stress tests")
	fs.BoolVar(&c.Verbose, "v", c.Verbose, "verbose output")
}

// Prepare resolves the repository, tools, targets, and a temporary QBE-Go
// build. Close releases the temporary build directory.
func (c *Config) Prepare(requireCQBE bool) error {
	root, err := FindRoot(c.Root)
	if err != nil {
		return err
	}
	c.Root = root

	if c.Target == "" {
		c.Target, err = defaultTarget()
		if err != nil {
			return err
		}
	}
	if c.CTarget == "" {
		c.CTarget = cTarget(c.Target)
	}
	if requireCQBE {
		if c.QbeC, err = resolveTool(c.QbeC); err != nil {
			return fmt.Errorf("C QBE binary: %w", err)
		}
	}
	if c.CC, err = resolveTool(c.CC); err != nil {
		return fmt.Errorf("C compiler: %w", err)
	}

	if c.QbeGo == "" {
		c.tmp, err = os.MkdirTemp("", "qbe-dev-")
		if err != nil {
			return err
		}
		out := filepath.Join(c.tmp, "qbe-go")
		if msg, err := run(c.Root, "go", "build", "-o", out, "./cmd/qbe-go"); err != nil {
			return fmt.Errorf("build qbe-go: %w\n%s", err, msg)
		}
		c.QbeGo = out
	} else if c.QbeGo, err = resolveTool(c.QbeGo); err != nil {
		return fmt.Errorf("QBE-Go binary: %w", err)
	}
	return nil
}

// Close removes a temporary QBE-Go build.
func (c *Config) Close() {
	if c.tmp != "" {
		_ = os.RemoveAll(c.tmp)
		c.tmp = ""
	}
}

func resolveTool(name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("empty path")
	}
	if strings.ContainsRune(name, os.PathSeparator) {
		abs, err := filepath.Abs(name)
		if err != nil {
			return "", err
		}
		if _, err := os.Stat(abs); err != nil {
			return "", err
		}
		return abs, nil
	}
	return exec.LookPath(name)
}

// FindRoot walks upward until it finds the module and test corpus.
func FindRoot(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			if info, err := os.Stat(filepath.Join(dir, "test")); err == nil && info.IsDir() {
				return dir, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("could not find repository root from %s", start)
		}
		dir = parent
	}
}

func defaultTarget() (string, error) {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "darwin/arm64":
		return "arm64_apple", nil
	case "linux/arm64":
		return "arm64", nil
	case "linux/amd64":
		return "amd64", nil
	case "linux/riscv64":
		return "riscv64", nil
	default:
		return "", fmt.Errorf("no default QBE-Go target for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
}

func cTarget(target string) string {
	if target == "amd64" {
		return "amd64_sysv"
	}
	return target
}

func (c *Config) requireNative() error {
	native := ""
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "darwin/arm64":
		native = "arm64_apple"
	case "linux/arm64":
		native = "arm64"
	case "linux/amd64":
		native = "amd64"
	case "linux/riscv64":
		native = "riscv64"
	}
	if c.Target != native {
		return fmt.Errorf("target %q cannot be assembled on %s/%s; use a native target or a matching container", c.Target, runtime.GOOS, runtime.GOARCH)
	}
	return nil
}

func (c *Config) workloadPath(name string) string {
	name = strings.TrimSuffix(name, ".ssa")
	return filepath.Join(c.Root, "test", name+".ssa")
}

// CorpusWorkloads returns all non-underscore tests, or all tests when
// -underscore was requested.
func (c *Config) CorpusWorkloads() ([]string, error) {
	paths, err := filepath.Glob(filepath.Join(c.Root, "test", "*.ssa"))
	if err != nil {
		return nil, err
	}
	var names []string
	for _, path := range paths {
		name := strings.TrimSuffix(filepath.Base(path), ".ssa")
		if !c.Underscore && strings.HasPrefix(name, "_") {
			continue
		}
		names = append(names, name)
	}
	return names, nil
}

// SelectedWorkloads applies positional names or returns the defaults.
func (c *Config) SelectedWorkloads(args, defaults []string) ([]string, error) {
	names := args
	if len(names) == 0 {
		names = defaults
	}
	out := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSuffix(name, ".ssa")
		if _, err := os.Stat(c.workloadPath(name)); err != nil {
			return nil, fmt.Errorf("workload %s: %w", name, err)
		}
		out = append(out, name)
	}
	return out, nil
}

func run(dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// textSize reads the executable text section from an ELF or Mach-O object.
func textSize(path string) (uint64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	if f, err := elf.NewFile(bytes.NewReader(data)); err == nil {
		if sec := f.Section(".text"); sec != nil {
			return sec.Size, nil
		}
		return 0, fmt.Errorf("%s: ELF object has no .text section", path)
	}
	if f, err := macho.NewFile(bytes.NewReader(data)); err == nil {
		if sec := f.Section("__text"); sec != nil {
			return sec.Size, nil
		}
		return 0, fmt.Errorf("%s: Mach-O object has no __text section", path)
	}
	return 0, fmt.Errorf("%s: unsupported object format", path)
}

// extractSection reads "# >>> name" ... "# <<<" blocks from a .ssa file.
func extractSection(text, what string) string {
	var out []string
	on := false
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "# >>> "+what) {
			on = true
			continue
		}
		if strings.HasPrefix(trimmed, "# <<<") {
			on = false
			continue
		}
		if !on {
			continue
		}
		line = strings.TrimPrefix(line, "# ")
		line = strings.TrimSuffix(line, "#")
		out = append(out, line)
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n")
}

func extractSectionFile(path, what string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return extractSection(string(data), what), nil
}

func ratio(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return a / b
}
