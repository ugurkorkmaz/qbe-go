// qbe-dev is the repository developer CLI. It wraps the Go tests, C QBE
// comparisons, and example runs so they do not depend on external scripts.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/ugurkorkmaz/qbe-go/internal/devtool"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "test":
		err = runTest(os.Args[2:])
	case "bench":
		err = runBench(os.Args[2:])
	case "example", "demo":
		err = runExample(os.Args[2:])
	case "playground":
		err = runPlayground(os.Args[2:])
	case "help", "-h", "--help":
		usage()
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "qbe-dev: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Print(`usage: qbe-dev <command> [flags]

commands:
  test      Run Go unit/compile tests; -runtime adds the opt-in runtime suite
  bench     Compare QBE-Go with the C QBE reference
              bench corpus    compile/assemble parity
              bench size      executable .text size
              bench time      compile time
              bench runtime   runtime, CPU time, and output parity
              bench budget    performance ceilings vs C QBE
              bench all       run all comparisons
  example   Build and run examples/hello.ssa
  playground Build the browser WASM playground; -serve starts a local server

Run "qbe-dev <command> -h" for command-specific flags.
`)
}

func runTest(args []string) error {
	fs := flag.NewFlagSet("test", flag.ExitOnError)
	root := fs.String("root", ".", "repository root")
	runtimeTests := fs.Bool("runtime", false, "also run the opt-in runtime suite")
	timeout := fs.String("timeout", "600s", "go test timeout")
	verbose := fs.Bool("v", false, "verbose go test output")
	target := fs.String("target", "", "QBE_TARGET for runtime tests")
	if err := fs.Parse(args); err != nil {
		return err
	}
	repo, err := devtool.FindRoot(*root)
	if err != nil {
		return err
	}
	if err := runGoTest(repo, *timeout, *verbose, *target, false); err != nil {
		return err
	}
	if *runtimeTests {
		if err := runGoTest(repo, *timeout, *verbose, *target, true); err != nil {
			return err
		}
	}
	return nil
}

func runGoTest(root, timeout string, verbose bool, target string, runtimeSuite bool) error {
	args := []string{"test", "-count=1", "-timeout", timeout}
	if verbose {
		args = append(args, "-v")
	}
	if runtimeSuite {
		args = append(args, "./test/...")
	} else {
		args = append(args, "./...")
	}
	cmd := exec.Command("go", args...)
	cmd.Dir = root
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = os.Environ()
	if runtimeSuite {
		cmd.Env = append(cmd.Env, "QBE_RUNTIME=1")
	}
	if target != "" {
		cmd.Env = append(cmd.Env, "QBE_TARGET="+target)
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go %v: %w", args, err)
	}
	return nil
}

func runBench(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("missing bench command (corpus, size, time, runtime, budget, all)")
	}
	sub := args[0]
	cfg := devtool.NewConfig()
	budgetOpts := devtool.DefaultBudgetOptions()
	fs := flag.NewFlagSet("bench "+sub, flag.ExitOnError)
	cfg.AddFlags(fs)
	if sub == "budget" {
		budgetOpts.AddFlags(fs)
	}
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if err := cfg.Prepare(true); err != nil {
		return err
	}
	defer cfg.Close()

	if sub == "budget" {
		if len(fs.Args()) != 0 {
			return fmt.Errorf("bench budget does not accept workload arguments")
		}
		corpus, err := cfg.CorpusWorkloads()
		if err != nil {
			return err
		}
		normal, err := cfg.SelectedWorkloads(nil, devtool.DefaultNormalWorkloads)
		if err != nil {
			return err
		}
		bf, err := cfg.SelectedWorkloads(nil, devtool.DefaultBFWorkloads)
		if err != nil {
			return err
		}
		return devtool.RunBudget(cfg, corpus, normal, bf, budgetOpts)
	}

	if sub == "all" {
		corpus, err := cfg.CorpusWorkloads()
		if err != nil {
			return err
		}
		sections := []struct {
			name string
			run  func() error
		}{
			{"corpus", func() error { return devtool.RunCorpus(cfg, corpus) }},
			{"size", func() error { return devtool.RunSize(cfg, corpus) }},
			{"time", func() error {
				names, err := cfg.SelectedWorkloads(nil, devtool.DefaultTimeWorkloads)
				if err != nil {
					return err
				}
				return devtool.RunTime(cfg, names)
			}},
			{"runtime", func() error {
				names, err := cfg.SelectedWorkloads(nil, devtool.DefaultRuntimeWorkloads)
				if err != nil {
					return err
				}
				return devtool.RunRuntime(cfg, names)
			}},
		}
		for _, section := range sections {
			fmt.Printf("\n==> %s\n", section.name)
			if err := section.run(); err != nil {
				return err
			}
		}
		return nil
	}

	var names []string
	var err error
	switch sub {
	case "corpus", "size":
		if len(fs.Args()) == 0 {
			names, err = cfg.CorpusWorkloads()
		} else {
			names, err = cfg.SelectedWorkloads(fs.Args(), nil)
		}
	case "time":
		names, err = cfg.SelectedWorkloads(fs.Args(), devtool.DefaultTimeWorkloads)
	case "runtime":
		names, err = cfg.SelectedWorkloads(fs.Args(), devtool.DefaultRuntimeWorkloads)
	default:
		return fmt.Errorf("unknown bench command %q", sub)
	}
	if err != nil {
		return err
	}

	switch sub {
	case "corpus":
		return devtool.RunCorpus(cfg, names)
	case "size":
		return devtool.RunSize(cfg, names)
	case "time":
		return devtool.RunTime(cfg, names)
	case "runtime":
		return devtool.RunRuntime(cfg, names)
	}
	return nil
}

func runExample(args []string) error {
	cfg := devtool.NewConfig()
	fs := flag.NewFlagSet("example", flag.ExitOnError)
	cfg.AddFlags(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := cfg.Prepare(false); err != nil {
		return err
	}
	defer cfg.Close()
	return devtool.RunExample(cfg)
}

func runPlayground(args []string) error {
	fs := flag.NewFlagSet("playground", flag.ExitOnError)
	root := fs.String("root", ".", "repository root")
	out := fs.String("out", "web", "playground output directory")
	serve := fs.Bool("serve", false, "serve the built playground over HTTP")
	addr := fs.String("addr", "127.0.0.1:8080", "listen address for -serve")
	if err := fs.Parse(args); err != nil {
		return err
	}
	repo, err := devtool.FindRoot(*root)
	if err != nil {
		return err
	}
	if err := devtool.BuildPlayground(repo, *out, devtool.PlaygroundVersion(repo)); err != nil {
		return err
	}
	if !*serve {
		fmt.Println("serve it with: go run ./cmd/qbe-dev playground -serve")
		return nil
	}
	dir := *out
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(repo, dir)
	}
	return devtool.ServePlayground(dir, *addr)
}
