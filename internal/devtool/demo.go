package devtool

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// RunExample builds QBE-Go and runs examples/hello.ssa end to end.
func RunExample(c *Config) error {
	if err := c.requireNative(); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "qbe-dev-example-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	src := filepath.Join(c.Root, "examples", "hello.ssa")
	asm := filepath.Join(dir, "hello.s")
	exe := filepath.Join(dir, "hello")
	if out, err := run(c.Root, c.QbeGo, "-t", c.Target, "-o", asm, src); err != nil {
		return fmt.Errorf("compile: %w\n%s", err, out)
	}
	if out, err := run(c.Root, c.CC, "-o", exe, asm); err != nil {
		return fmt.Errorf("assemble/link: %w\n%s", err, out)
	}
	res := runProgram(exe, 10*time.Second)
	if res.err != nil {
		return fmt.Errorf("run: %w\n%s", res.err, res.out)
	}
	info, _ := os.Stat(asm)
	fmt.Print(res.out)
	if info != nil {
		fmt.Printf("generated assembly: %d bytes\n", info.Size())
	}
	if strings.TrimSpace(res.out) == "" {
		return fmt.Errorf("example produced no output")
	}
	return nil
}
