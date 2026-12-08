package devtool

import (
	"fmt"
	"os"
	"text/tabwriter"
)

// RunCorpus compiles and assembles each workload with both backends.
func RunCorpus(c *Config, names []string) error {
	if err := c.requireNative(); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "qbe-dev-corpus-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "workload\tqbe-go\tqbe-c")
	var goOK, cOK, failures int
	for _, name := range names {
		gok, gerr := c.compileAssemble(c.QbeGo, c.Target, name, dir, "go")
		cok, cerr := c.compileAssemble(c.QbeC, c.CTarget, name, dir, "c")
		gs, cs := "fail", "fail"
		if gok {
			gs = "ok"
			goOK++
		} else {
			failures++
		}
		if cok {
			cs = "ok"
			cOK++
		} else {
			failures++
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", name, gs, cs)
		if c.Verbose {
			if gerr != nil {
				fmt.Fprintf(os.Stderr, "%s (qbe-go): %v\n", name, gerr)
			}
			if cerr != nil {
				fmt.Fprintf(os.Stderr, "%s (qbe-c): %v\n", name, cerr)
			}
		}
	}
	w.Flush()
	fmt.Printf("\nqbe-go: %d/%d  qbe-c: %d/%d\n", goOK, len(names), cOK, len(names))
	if failures > 0 {
		return fmt.Errorf("%d compile/assemble failure(s)", failures)
	}
	return nil
}
