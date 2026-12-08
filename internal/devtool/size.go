package devtool

import (
	"fmt"
	"math"
	"os"
	"sort"
	"text/tabwriter"
)

type sizeRow struct {
	name string
	goB  uint64
	cB   uint64
}

// RunSize compares executable text sizes for each workload.
func RunSize(c *Config, names []string) error {
	if err := c.requireNative(); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "qbe-dev-size-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "workload\tqbe-go\tqbe-c\tdelta\tratio")
	var rows []sizeRow
	failures := 0
	for _, name := range names {
		_, gs, gerr := c.buildObject(c.QbeGo, c.Target, name, dir, "go")
		_, cs, cerr := c.buildObject(c.QbeC, c.CTarget, name, dir, "c")
		if gerr != nil || cerr != nil {
			failures++
			fmt.Fprintf(w, "%s\t%s\t%s\t-\t-\n", name, sizeStatus(gs, gerr), sizeStatus(cs, cerr))
			if c.Verbose {
				if gerr != nil {
					fmt.Fprintf(os.Stderr, "%s (qbe-go): %v\n", name, gerr)
				}
				if cerr != nil {
					fmt.Fprintf(os.Stderr, "%s (qbe-c): %v\n", name, cerr)
				}
			}
			continue
		}
		rows = append(rows, sizeRow{name, gs, cs})
		fmt.Fprintf(w, "%s\t%d B\t%d B\t%+d\t%.2fx\n", name, gs, cs, int64(gs)-int64(cs), float64(gs)/float64(cs))
	}
	w.Flush()
	if len(rows) == 0 {
		return fmt.Errorf("no workloads could be measured")
	}

	var totalGo, totalC uint64
	ratios := make([]float64, 0, len(rows))
	smaller, equal, larger := 0, 0, 0
	for _, row := range rows {
		totalGo += row.goB
		totalC += row.cB
		r := float64(row.goB) / float64(row.cB)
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

	fmt.Printf("\ntests: %d\n", len(rows))
	fmt.Printf("total text: qbe-go=%d B qbe-c=%d B delta=%+d B ratio=%.2fx\n",
		totalGo, totalC, int64(totalGo)-int64(totalC), float64(totalGo)/float64(totalC))
	fmt.Printf("geomean: %.2fx  median: %.2fx\n", geomean, median)
	fmt.Printf("smaller/equal/larger: %d/%d/%d\n", smaller, equal, larger)
	if failures > 0 {
		return fmt.Errorf("%d workload(s) could not be measured", failures)
	}
	return nil
}

func sizeStatus(size uint64, err error) string {
	if err != nil {
		return "fail"
	}
	return fmt.Sprintf("%d B", size)
}
