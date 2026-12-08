package devtool

import (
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
