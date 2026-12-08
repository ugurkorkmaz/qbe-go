package devtool

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
)

func measureCompile(c *Config, bin, target, src string, warmup, rounds int) (time.Duration, error) {
	for i := 0; i < warmup; i++ {
		if out, err := run(c.Root, bin, "-t", target, "-o", os.DevNull, src); err != nil {
			return 0, fmt.Errorf("compile %s: %w\n%s", src, err, out)
		}
	}
	samples := make([]time.Duration, 0, rounds)
	for i := 0; i < rounds; i++ {
		start := time.Now()
		out, err := run(c.Root, bin, "-t", target, "-o", os.DevNull, src)
		if err != nil {
			return 0, fmt.Errorf("compile %s: %w\n%s", src, err, out)
		}
		samples = append(samples, time.Since(start))
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	return samples[len(samples)/2], nil
}

// RunTime compares compile time for the selected workloads.
func RunTime(c *Config, names []string) error {
	dir, err := os.MkdirTemp("", "qbe-dev-time-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	empty := filepath.Join(dir, "empty.ssa")
	if err := os.WriteFile(empty, []byte("function $empty() {\n@start\n\tret\n}\n"), 0644); err != nil {
		return err
	}
	floorGo, err := measureCompile(c, c.QbeGo, c.Target, empty, 10, 25)
	if err != nil {
		return err
	}
	floorC, err := measureCompile(c, c.QbeC, c.CTarget, empty, 10, 25)
	if err != nil {
		return err
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "workload\tgo wall\tc wall\tratio\tgo work\tc work\tratio")
	var goTotal, cTotal, goWorkTotal, cWorkTotal time.Duration
	for _, name := range names {
		src := c.workloadPath(name)
		rounds := c.Iterations
		if rounds < 1 {
			rounds = 1
		}
		if strings.HasPrefix(name, "_bf") && rounds > 3 {
			rounds = 3
		}
		gw, err := measureCompile(c, c.QbeGo, c.Target, src, 5, rounds)
		if err != nil {
			return err
		}
		cw, err := measureCompile(c, c.QbeC, c.CTarget, src, 5, rounds)
		if err != nil {
			return err
		}
		goWork, cWork := gw-floorGo, cw-floorC
		if goWork < 0 {
			goWork = 0
		}
		if cWork < 0 {
			cWork = 0
		}
		goTotal += gw
		cTotal += cw
		goWorkTotal += goWork
		cWorkTotal += cWork
		fmt.Fprintf(w, "%s\t%.2f ms\t%.2f ms\t%.2fx\t%.2f ms\t%.2f ms\t%.2fx\n",
			name, float64(gw)/float64(time.Millisecond), float64(cw)/float64(time.Millisecond), ratio(float64(gw), float64(cw)),
			float64(goWork)/float64(time.Millisecond), float64(cWork)/float64(time.Millisecond), ratio(float64(goWork), float64(cWork)))
	}
	w.Flush()
	fmt.Printf("\nstartup floor: qbe-go=%.2f ms qbe-c=%.2f ms\n",
		float64(floorGo)/float64(time.Millisecond), float64(floorC)/float64(time.Millisecond))
	fmt.Printf("total: qbe-go=%.2f ms qbe-c=%.2f ms ratio=%.2fx\n",
		float64(goTotal)/float64(time.Millisecond), float64(cTotal)/float64(time.Millisecond), ratio(float64(goTotal), float64(cTotal)))
	fmt.Printf("compile work: qbe-go=%.2f ms qbe-c=%.2f ms ratio=%.2fx\n",
		float64(goWorkTotal)/float64(time.Millisecond), float64(cWorkTotal)/float64(time.Millisecond), ratio(float64(goWorkTotal), float64(cWorkTotal)))
	fmt.Println("Ratios are QBE-Go / C QBE; below 1.00x means QBE-Go is faster.")
	return nil
}
