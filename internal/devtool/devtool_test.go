package devtool

import (
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestExtractSection(t *testing.T) {
	const src = `# >>> driver
# int main(void) { return 0; }
# <<<
# >>> output
# hello
# <<<
`
	if got := extractSection(src, "driver"); got != "int main(void) { return 0; }" {
		t.Fatalf("driver = %q", got)
	}
	if got := extractSection(src, "output"); got != "hello" {
		t.Fatalf("output = %q", got)
	}
}

func TestCTarget(t *testing.T) {
	if got := cTarget("amd64"); got != "amd64_sysv" {
		t.Fatalf("amd64 -> %q", got)
	}
	if got := cTarget("arm64_apple"); got != "arm64_apple" {
		t.Fatalf("arm64_apple -> %q", got)
	}
}

func TestFindRoot(t *testing.T) {
	root, err := FindRoot(".")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatal(err)
	}
}

func TestTextSize(t *testing.T) {
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("no C compiler available")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "t.c")
	obj := filepath.Join(dir, "t.o")
	if err := os.WriteFile(src, []byte("int f(void) { return 42; }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(cc, "-c", src, "-o", obj).CombinedOutput(); err != nil {
		t.Fatalf("cc: %v\n%s", err, out)
	}
	size, err := textSize(obj)
	if err != nil {
		t.Fatal(err)
	}
	if size == 0 {
		t.Fatal("empty .text section")
	}
}

func TestSubtractFloor(t *testing.T) {
	if got := subtractFloor(3*time.Second, time.Second); got != 2*time.Second {
		t.Fatalf("subtractFloor = %v, want 2s", got)
	}
	if got := subtractFloor(time.Second, 3*time.Second); got != 0 {
		t.Fatalf("subtractFloor clamped = %v, want 0", got)
	}
}

// Two workloads sampled at 2.9ms and 3.4ms against a 3.0ms floor have 0.3ms of
// total work. Per-file clamping would report 0.4ms (the 2.9ms sample clamps to
// zero); the aggregate subtracts the floor once from the summed samples.
func TestAggregateWorkSubtractsFloorOnce(t *testing.T) {
	const floor = 3 * time.Millisecond
	samples := []time.Duration{2900 * time.Microsecond, 3400 * time.Microsecond}
	var sum time.Duration
	for _, s := range samples {
		sum += s
	}
	if got := aggregateWork(sum, len(samples), floor); got != 300*time.Microsecond {
		t.Fatalf("aggregateWork = %v, want 300µs", got)
	}
}

func TestAggregateWorkClampsAtZero(t *testing.T) {
	const floor = 3 * time.Millisecond
	if got := aggregateWork(5*time.Millisecond, 2, floor); got != 0 {
		t.Fatalf("aggregateWork below floor = %v, want 0", got)
	}
}

// A tiny workload whose sample is below the floor must not turn into a
// negative or inflated single-file denominator: it clamps to zero, and
// workRatio then fails closed for a zero C denominator with non-zero Go work.
func TestTinyWorkloadNoiseIsFailClosed(t *testing.T) {
	goWork := subtractFloor(3700*time.Microsecond, 3730*time.Microsecond)
	cWork := subtractFloor(2740*time.Microsecond, 2740*time.Microsecond)
	if goWork != 0 || cWork != 0 {
		t.Fatalf("clamped work = %v, %v; want 0, 0", goWork, cWork)
	}
	if got := workRatio(goWork, cWork); got != 0 {
		t.Fatalf("workRatio(0, 0) = %v, want 0", got)
	}
	if got := workRatio(time.Millisecond, cWork); !math.IsInf(got, 1) {
		t.Fatalf("workRatio(1ms, 0) = %v, want +Inf", got)
	}
}

func TestBudgetRoundsHonorsIterations(t *testing.T) {
	for _, iters := range []int{1, 3, 9} {
		got, err := budgetRounds(&Config{Iterations: iters})
		if err != nil {
			t.Fatalf("budgetRounds(%d): %v", iters, err)
		}
		if got != iters {
			t.Fatalf("budgetRounds(%d) = %d, want %d", iters, got, iters)
		}
	}
	if _, err := budgetRounds(&Config{Iterations: 0}); err == nil {
		t.Fatal("budgetRounds(0) succeeded, want error")
	}
}

func TestWorkRatio(t *testing.T) {
	cases := []struct {
		goWork, cWork time.Duration
		want          float64
	}{
		{2 * time.Second, time.Second, 2},
		{time.Second, time.Second, 1},
		{0, 0, 0},
	}
	for _, tc := range cases {
		if got := workRatio(tc.goWork, tc.cWork); got != tc.want {
			t.Fatalf("workRatio(%v, %v) = %v, want %v", tc.goWork, tc.cWork, got, tc.want)
		}
	}
}
