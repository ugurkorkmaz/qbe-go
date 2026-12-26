package devtool

import (
	"flag"
	"fmt"
	"math"
	"os"
	"text/tabwriter"
	"time"
)

// BudgetOptions controls the performance ceilings checked by
// "qbe-dev bench budget". Ratios are QBE-Go divided by C QBE, so lower is
// better.
type BudgetOptions struct {
	MaxSizeRatio    float64
	MaxNormalWork   float64
	MaxBF99Work     float64
	MaxBFMandelWork float64
	SkipSize        bool
	SkipTime        bool
}

// DefaultBudgetOptions returns budgets with enough headroom for CI noise but
// tight enough to catch meaningful regressions.
func DefaultBudgetOptions() BudgetOptions {
	return BudgetOptions{
		MaxSizeRatio:    1.05,
		MaxNormalWork:   2.00,
		MaxBF99Work:     2.40,
		MaxBFMandelWork: 2.40,
	}
}

// AddFlags registers budget-specific flags.
func (o *BudgetOptions) AddFlags(fs *flag.FlagSet) {
	fs.Float64Var(&o.MaxSizeRatio, "max-size", o.MaxSizeRatio, "maximum corpus .text ratio")
	fs.Float64Var(&o.MaxNormalWork, "max-normal", o.MaxNormalWork, "maximum normal-SSA compile-work ratio")
	fs.Float64Var(&o.MaxBF99Work, "max-bf99", o.MaxBF99Work, "maximum _bf99 compile-work ratio")
	fs.Float64Var(&o.MaxBFMandelWork, "max-bfmandel", o.MaxBFMandelWork, "maximum _bfmandel compile-work ratio")
	fs.BoolVar(&o.SkipSize, "skip-size", o.SkipSize, "skip the corpus .text size check")
	fs.BoolVar(&o.SkipTime, "skip-time", o.SkipTime, "skip compile-work checks")
}

type budgetCheck struct {
	name  string
	value float64
	limit float64
	ok    bool
}

func (c budgetCheck) print(w *tabwriter.Writer) {
	status := "ok"
	if !c.ok {
		status = "FAIL"
	}
	fmt.Fprintf(w, "%s\t%.2fx\t<= %.2fx\t%s\n", c.name, c.value, c.limit, status)
}

// RunBudget measures deterministic corpus sizes and sampled compile work, then
// fails if any result exceeds its configured ceiling.
func RunBudget(c *Config, corpus, normal, bf []string, opts BudgetOptions) error {
	if err := c.requireNative(); err != nil {
		return err
	}

	var checks []budgetCheck
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "check\tvalue\tbudget\tstatus")

	if !opts.SkipSize {
		summary, err := measureSizes(c, corpus)
		if err != nil {
			return err
		}
		if summary.failures > 0 {
			return fmt.Errorf("%d workload(s) could not be measured for size budget", summary.failures)
		}
		check := budgetCheck{
			name:  "corpus .text ratio",
			value: summary.ratio(),
			limit: opts.MaxSizeRatio,
			ok:    summary.ratio() <= opts.MaxSizeRatio,
		}
		checks = append(checks, check)
		check.print(w)
	}

	if !opts.SkipTime {
		empty, err := os.CreateTemp("", "qbe-dev-empty-*.ssa")
		if err != nil {
			return err
		}
		emptyPath := empty.Name()
		if _, err := empty.WriteString("function $empty() {\n@start\n\tret\n}\n"); err != nil {
			_ = empty.Close()
			_ = os.Remove(emptyPath)
			return err
		}
		if err := empty.Close(); err != nil {
			_ = os.Remove(emptyPath)
			return err
		}
		defer os.Remove(emptyPath)

		rounds, err := budgetRounds(c)
		if err != nil {
			return err
		}

		floorGo, floorC, err := measureCompilePair(c, emptyPath, 3, rounds)
		if err != nil {
			return err
		}

		normalGo, normalC, err := measureWork(c, normal, floorGo, floorC, rounds)
		if err != nil {
			return err
		}
		normalRatio := workRatio(normalGo["total"], normalC["total"])
		check := budgetCheck{
			name:  fmt.Sprintf("normal compile work (%d workloads)", len(normal)),
			value: normalRatio,
			limit: opts.MaxNormalWork,
			ok:    normalRatio <= opts.MaxNormalWork,
		}
		checks = append(checks, check)
		check.print(w)

		if len(bf) > 0 {
			bfGo, bfC, err := measureWork(c, bf, floorGo, floorC, rounds)
			if err != nil {
				return err
			}
			for _, name := range bf {
				ratio := workRatio(bfGo[name], bfC[name])
				limit := opts.MaxBF99Work
				label := "_bf99 compile work"
				if name == "_bfmandel" {
					limit = opts.MaxBFMandelWork
					label = "_bfmandel compile work"
				}
				check := budgetCheck{
					name:  label,
					value: ratio,
					limit: limit,
					ok:    ratio <= limit,
				}
				checks = append(checks, check)
				check.print(w)
			}
		}
	}
	w.Flush()

	failed := 0
	for _, check := range checks {
		if !check.ok {
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d performance budget check(s) failed", failed)
	}
	return nil
}

// budgetRounds returns the number of timed rounds per workload. It is the
// single source for -iters so every budget measurement honors the same count.
func budgetRounds(c *Config) (int, error) {
	if c.Iterations < 1 {
		return 0, fmt.Errorf("-iters must be at least 1, got %d", c.Iterations)
	}
	return c.Iterations, nil
}

// measureWork returns compile-work totals for the selected workloads. CPU time
// is used instead of wall time because process scheduling makes wall-time
// ratios unnecessarily noisy on shared CI hosts.
//
// Per-workload values subtract the startup floor individually (used for the
// single-file ratios). The "total" subtracts the floor once from the summed
// samples, so the startup floor's measurement noise is not clamped to zero
// separately for every tiny workload.
func measureWork(c *Config, names []string, floorGo, floorC compileSample, rounds int) (map[string]time.Duration, map[string]time.Duration, error) {
	goWork := make(map[string]time.Duration, len(names))
	cWork := make(map[string]time.Duration, len(names))
	var goSum, cSum time.Duration
	for _, name := range names {
		g, cs, err := measureCompilePair(c, c.workloadPath(name), 3, rounds)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", name, err)
		}
		goWork[name] = subtractFloor(g.cpu, floorGo.cpu)
		cWork[name] = subtractFloor(cs.cpu, floorC.cpu)
		goSum += g.cpu
		cSum += cs.cpu
	}
	if len(names) > 0 {
		goWork["total"] = aggregateWork(goSum, len(names), floorGo.cpu)
		cWork["total"] = aggregateWork(cSum, len(names), floorC.cpu)
	}
	return goWork, cWork, nil
}

// aggregateWork removes n startup floors from the summed workload samples.
func aggregateWork(sum time.Duration, n int, floor time.Duration) time.Duration {
	return subtractFloor(sum, time.Duration(n)*floor)
}

func subtractFloor(value, floor time.Duration) time.Duration {
	if value <= floor {
		return 0
	}
	return value - floor
}

func workRatio(goWork, cWork time.Duration) float64 {
	if cWork <= 0 {
		if goWork <= 0 {
			return 0
		}
		return math.Inf(1)
	}
	return float64(goWork) / float64(cWork)
}
