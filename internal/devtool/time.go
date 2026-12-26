package devtool

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
)

type compileSample struct {
	wall time.Duration
	cpu  time.Duration
}

// goCompileEnv pins the Go compiler child to one P. CPU time is measured for
// the whole child process, including Go runtime and GC threads, while C QBE is
// single-threaded; a single P keeps the two CPU measurements comparable.
var goCompileEnv = []string{"GOMAXPROCS=1"}

func runCompileSample(c *Config, bin, target, src string, env ...string) (compileSample, error) {
	cmd := exec.Command(bin, "-t", target, "-o", os.DevNull, src)
	cmd.Dir = c.Root
	cmd.Env = append(os.Environ(), env...)
	start := time.Now()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return compileSample{}, fmt.Errorf("compile %s: %w\n%s", src, err, out)
	}
	sample := compileSample{wall: time.Since(start)}
	if cmd.ProcessState != nil {
		sample.cpu = cmd.ProcessState.UserTime() + cmd.ProcessState.SystemTime()
	}
	return sample, nil
}

func medianSample(samples []compileSample) compileSample {
	walls := make([]time.Duration, len(samples))
	cpus := make([]time.Duration, len(samples))
	for i, sample := range samples {
		walls[i] = sample.wall
		cpus[i] = sample.cpu
	}
	sort.Slice(walls, func(i, j int) bool { return walls[i] < walls[j] })
	sort.Slice(cpus, func(i, j int) bool { return cpus[i] < cpus[j] })
	return compileSample{
		wall: walls[len(walls)/2],
		cpu:  cpus[len(cpus)/2],
	}
}

func measureCompile(c *Config, bin, target, src string, warmup, rounds int) (time.Duration, error) {
	for i := 0; i < warmup; i++ {
		if out, err := run(c.Root, bin, "-t", target, "-o", os.DevNull, src); err != nil {
			return 0, fmt.Errorf("compile %s: %w\n%s", src, err, out)
		}
	}
	samples := make([]compileSample, 0, rounds)
	for i := 0; i < rounds; i++ {
		sample, err := runCompileSample(c, bin, target, src)
		if err != nil {
			return 0, err
		}
		samples = append(samples, sample)
	}
	return medianSample(samples).wall, nil
}

// measureCompilePair alternates Go and C QBE runs so CPU-frequency changes or
// transient host load affect both sides similarly. It returns the median
// wall/CPU sample for each backend.
func measureCompilePair(c *Config, src string, warmup, rounds int) (compileSample, compileSample, error) {
	for i := 0; i < warmup; i++ {
		if _, err := runCompileSample(c, c.QbeGo, c.Target, src, goCompileEnv...); err != nil {
			return compileSample{}, compileSample{}, err
		}
		if _, err := runCompileSample(c, c.QbeC, c.CTarget, src); err != nil {
			return compileSample{}, compileSample{}, err
		}
	}
	goSamples := make([]compileSample, 0, rounds)
	cSamples := make([]compileSample, 0, rounds)
	for i := 0; i < rounds; i++ {
		if i%2 == 0 {
			g, err := runCompileSample(c, c.QbeGo, c.Target, src, goCompileEnv...)
			if err != nil {
				return compileSample{}, compileSample{}, err
			}
			cs, err := runCompileSample(c, c.QbeC, c.CTarget, src)
			if err != nil {
				return compileSample{}, compileSample{}, err
			}
			goSamples = append(goSamples, g)
			cSamples = append(cSamples, cs)
		} else {
			cs, err := runCompileSample(c, c.QbeC, c.CTarget, src)
			if err != nil {
				return compileSample{}, compileSample{}, err
			}
			g, err := runCompileSample(c, c.QbeGo, c.Target, src, goCompileEnv...)
			if err != nil {
				return compileSample{}, compileSample{}, err
			}
			cSamples = append(cSamples, cs)
			goSamples = append(goSamples, g)
		}
	}
	return medianSample(goSamples), medianSample(cSamples), nil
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
