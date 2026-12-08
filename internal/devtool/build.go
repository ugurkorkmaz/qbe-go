package devtool

import (
	"fmt"
	"path/filepath"
	"strings"
)

func safeName(name string) string {
	name = strings.TrimSuffix(name, ".ssa")
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", " ", "_")
	return replacer.Replace(name)
}

// buildObject compiles one workload and assembles it, returning the object
// path and its executable text size.
func (c *Config) buildObject(bin, target, name, dir, prefix string) (string, uint64, error) {
	base := prefix + "-" + safeName(name)
	asm := filepath.Join(dir, base+".s")
	obj := filepath.Join(dir, base+".o")
	if out, err := run(c.Root, bin, "-t", target, "-o", asm, c.workloadPath(name)); err != nil {
		return "", 0, fmt.Errorf("compile: %w\n%s", err, out)
	}
	if out, err := run(c.Root, c.CC, "-c", asm, "-o", obj); err != nil {
		return "", 0, fmt.Errorf("assemble: %w\n%s", err, out)
	}
	size, err := textSize(obj)
	if err != nil {
		return "", 0, err
	}
	return obj, size, nil
}

// compileAssemble reports whether one workload compiles and assembles.
func (c *Config) compileAssemble(bin, target, name, dir, prefix string) (bool, error) {
	_, _, err := c.buildObject(bin, target, name, dir, prefix)
	return err == nil, err
}
