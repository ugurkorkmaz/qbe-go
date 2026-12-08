package devtool

import (
	"fmt"
	"math"
	"os"
	"sort"
	"text/tabwriter"
)

type sizeRow struct {
	name  string
	goB   uint64
	cB    uint64
	goErr error
	cErr  error
}

type sizeSummary struct {
	rows     []sizeRow
	totalGo  uint64
	totalC   uint64
	failures int
}

func (s sizeSummary) ratio() float64 {
	if s.totalC == 0 {
		return 0
	}
	return float64(s.totalGo) / float64(s.totalC)
}

// measureSizes compiles and assembles every workload with both backends and
// returns the object text sizes. It does not print per-workload rows; callers
// decide how much detail to show.
func measureSizes(c *Config, names []string) (sizeSummary, error) {
	dir, err := os.MkdirTemp("", "qbe-dev-size-")
	if err != nil {
		return sizeSummary{}, err
	}
	defer os.RemoveAll(dir)

	var summary sizeSummary
	for _, name := range names {
		_, gs, gerr := c.buildObject(c.QbeGo, c.Target, name, dir, "go")
		_, cs, cerr := c.buildObject(c.QbeC, c.CTarget, name, dir, "c")
		row := sizeRow{name: name, goB: gs, cB: cs, goErr: gerr, cErr: cerr}
		summary.rows = append(summary.rows, row)
		if gerr != nil || cerr != nil {
			summary.failures++
			continue
		}
		summary.totalGo += gs
		summary.totalC += cs
	}
	if len(summary.rows) == 0 {
		return sizeSummary{}, fmt.Errorf("no workloads could be measured")
	}
	return summary, nil
}

// RunSize compares executable text sizes for each workload.
func RunSize(c *Config, names []string) error {
	if err := c.requireNative(); err != nil {
		return err
	}
	summary, err := measureSizes(c, names)
	if err != nil {
		return err
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "workload\tqbe-go\tqbe-c\tdelta\tratio")
	ratios := make([]float64, 0, len(summary.rows))
	smaller, equal, larger := 0, 0, 0
	for _, row := range summary.rows {
		if row.goErr != nil || row.cErr != nil {
			fmt.Fprintf(w, "%s\t%s\t%s\t-\t-\n", row.name, sizeStatus(row.goB, row.goErr), sizeStatus(row.cB, row.cErr))
			if c.Verbose {
				if row.goErr != nil {
					fmt.Fprintf(os.Stderr, "%s (qbe-go): %v\n", row.name, row.goErr)
				}
				if row.cErr != nil {
					fmt.Fprintf(os.Stderr, "%s (qbe-c): %v\n", row.name, row.cErr)
				}
			}
			continue
		}
		r := float64(row.goB) / float64(row.cB)
		fmt.Fprintf(w, "%s\t%d B\t%d B\t%+d\t%.2fx\n", row.name, row.goB, row.cB, int64(row.goB)-int64(row.cB), r)
		ratios = append(ratios, r)
		switch {
		case r < 1:
			smaller++
		case r > 1:
			larger++
		default:
			equal++
		}
	}
	w.Flush()
	if len(ratios) == 0 {
		return fmt.Errorf("no workloads could be measured")
	}

	sort.Float64s(ratios)
	geomean := 0.0
	for _, r := range ratios {
		geomean += math.Log(r)
	}
	geomean = math.Exp(geomean / float64(len(ratios)))
	median := ratios[len(ratios)/2]
	if len(ratios)%2 == 0 {
		median = (ratios[len(ratios)/2-1] + ratios[len(ratios)/2]) / 2
	}

	fmt.Printf("\ntests: %d\n", len(ratios))
	fmt.Printf("total text: qbe-go=%d B qbe-c=%d B delta=%+d B ratio=%.2fx\n",
		summary.totalGo, summary.totalC, int64(summary.totalGo)-int64(summary.totalC), summary.ratio())
	fmt.Printf("geomean: %.2fx  median: %.2fx\n", geomean, median)
	fmt.Printf("smaller/equal/larger: %d/%d/%d\n", smaller, equal, larger)
	if summary.failures > 0 {
		return fmt.Errorf("%d workload(s) could not be measured", summary.failures)
	}
	return nil
}

func sizeStatus(size uint64, err error) string {
	if err != nil {
		return "fail"
	}
	return fmt.Sprintf("%d B", size)
}
