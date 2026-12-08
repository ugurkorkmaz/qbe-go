package devtool

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
)

type runResult struct {
	out  string
	cpu  time.Duration
	wall time.Duration
	err  error
}

func runProgram(exe string, timeout time.Duration) runResult {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "a", "b", "c")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	start := time.Now()
	err := cmd.Run()
	res := runResult{
		out:  stdout.String(),
		wall: time.Since(start),
		err:  err,
	}
	if cmd.ProcessState != nil {
		res.cpu = cmd.ProcessState.UserTime() + cmd.ProcessState.SystemTime()
	}
	if ctx.Err() != nil {
		res.err = fmt.Errorf("timeout")
	}
	if err != nil && stderr.Len() > 0 {
		res.out += stderr.String()
	}
	return res
}

func (c *Config) buildExecutable(bin, target, name, dir, prefix, driver string) (string, error) {
	asm := filepath.Join(dir, prefix+"-"+safeName(name)+".s")
	exe := filepath.Join(dir, prefix+"-"+safeName(name))
	if out, err := run(c.Root, bin, "-t", target, "-o", asm, c.workloadPath(name)); err != nil {
		return "", fmt.Errorf("compile: %w\n%s", err, out)
	}
	args := []string{"-o", exe, asm}
	if runtime.GOOS == "linux" {
		args = append([]string{"-no-pie"}, args...)
	}
	if driver != "" {
		args = append(args, driver)
	}
	if out, err := run(c.Root, c.CC, args...); err != nil {
		return "", fmt.Errorf("link: %w\n%s", err, out)
	}
	return exe, nil
}

func outputMatches(out string, err error, expected string) bool {
	if expected != "" {
		return strings.TrimRight(out, "\n") == expected
	}
	return err == nil
}

func median(values []time.Duration) time.Duration {
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	return values[len(values)/2]
}

// RunRuntime compares generated-code runtime and output for each workload.
func RunRuntime(c *Config, names []string) error {
	if err := c.requireNative(); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "qbe-dev-runtime-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "workload\tgo cpu\tc cpu\tratio\tgo wall\tc wall\tratio\toutput")
	failures := 0
	for _, name := range names {
		srcPath := c.workloadPath(name)
		driver, err := extractSectionFile(srcPath, "driver")
		if err != nil {
			return err
		}
		expected, err := extractSectionFile(srcPath, "output")
		if err != nil {
			return err
		}
		driverPath := ""
		if driver != "" {
			driverPath = filepath.Join(dir, safeName(name)+".driver.c")
			if err := os.WriteFile(driverPath, []byte(driver+"\n"), 0644); err != nil {
				return err
			}
		}
		goExe, err := c.buildExecutable(c.QbeGo, c.Target, name, dir, "go", driverPath)
		if err != nil {
			return fmt.Errorf("%s (qbe-go): %w", name, err)
		}
		cExe, err := c.buildExecutable(c.QbeC, c.CTarget, name, dir, "c", driverPath)
		if err != nil {
			return fmt.Errorf("%s (qbe-c): %w", name, err)
		}

		goCheck := runProgram(goExe, 20*time.Second)
		cCheck := runProgram(cExe, 20*time.Second)
		goOK := outputMatches(goCheck.out, goCheck.err, expected)
		cOK := outputMatches(cCheck.out, cCheck.err, expected)
		if !goOK || !cOK {
			failures++
			status := "ok"
			if !goOK {
				status = "qbe-go mismatch"
			}
			if !cOK {
				status = "qbe-c mismatch"
			}
			fmt.Fprintf(w, "%s\t-\t-\t-\t-\t-\t-\t%s\n", name, status)
			if c.Verbose {
				if !goOK {
					fmt.Fprintf(os.Stderr, "%s qbe-go output:\n%s\n", name, goCheck.out)
				}
				if !cOK {
					fmt.Fprintf(os.Stderr, "%s qbe-c output:\n%s\n", name, cCheck.out)
				}
			}
			continue
		}

		for i := 0; i < 2; i++ {
			runProgram(goExe, 20*time.Second)
			runProgram(cExe, 20*time.Second)
		}
		rounds := c.Iterations
		if rounds < 1 {
			rounds = 1
		}
		if strings.HasPrefix(name, "_bf") && rounds > 3 {
			rounds = 3
		}
		var goCPU, cCPU, goWall, cWall []time.Duration
		for r := 0; r < rounds; r++ {
			if r%2 == 0 {
				g := runProgram(goExe, 20*time.Second)
				cres := runProgram(cExe, 20*time.Second)
				goCPU, goWall = append(goCPU, g.cpu), append(goWall, g.wall)
				cCPU, cWall = append(cCPU, cres.cpu), append(cWall, cres.wall)
			} else {
				cres := runProgram(cExe, 20*time.Second)
				g := runProgram(goExe, 20*time.Second)
				cCPU, cWall = append(cCPU, cres.cpu), append(cWall, cres.wall)
				goCPU, goWall = append(goCPU, g.cpu), append(goWall, g.wall)
			}
		}
		gCPU, cCPUMed := median(goCPU), median(cCPU)
		gWall, cWallMed := median(goWall), median(cWall)
		fmt.Fprintf(w, "%s\t%.3f ms\t%.3f ms\t%.2fx\t%.2f ms\t%.2f ms\t%.2fx\tok\n",
			name,
			float64(gCPU)/float64(time.Millisecond), float64(cCPUMed)/float64(time.Millisecond), ratio(float64(gCPU), float64(cCPUMed)),
			float64(gWall)/float64(time.Millisecond), float64(cWallMed)/float64(time.Millisecond), ratio(float64(gWall), float64(cWallMed)))
	}
	w.Flush()
	fmt.Println("\nCPU and wall ratios are QBE-Go / C QBE; output must match the >>> output section.")
	if failures > 0 {
		return fmt.Errorf("%d runtime/output mismatch(es)", failures)
	}
	return nil
}
