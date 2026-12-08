#!/bin/sh
# Compare compile time between QBE-Go and the C QBE reference backend.
#
# Requires: go, python3, and the C QBE binary on PATH or via QBE=...
#
# Total wall time includes process startup. To estimate actual compile work,
# the script also measures an empty function and subtracts that floor. The
# compile-work table only includes workloads where the remaining time is large
# enough to be meaningful.
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT HUP INT TERM

qbe=${QBE:-$(command -v qbe || true)}
target=${QBE_TARGET:-arm64_apple}
iters=${QBE_BENCH_ITERS:-21}
python=${PYTHON:-python3}

if [ -z "$qbe" ] || [ ! -x "$qbe" ]; then
	echo "qbe reference binary not found; set QBE=/path/to/qbe" >&2
	exit 1
fi
if ! command -v "$python" >/dev/null 2>&1; then
	echo "python3 not found; set PYTHON=/path/to/python3" >&2
	exit 1
fi

echo "==> building qbe-go"
(cd "$root" && go build -o "$tmp/qbe-go" ./cmd/qbe-go)

echo "==> benchmarking (median wall time, ms)"
"$python" - "$tmp/qbe-go" "$qbe" "$root" "$tmp" "$target" "$iters" <<'PY'
import os
import statistics
import subprocess
import sys
import time

qbe_go, qbe_c, root, tmp, target, iters = sys.argv[1:]
iters = int(iters)
empty = os.path.join(tmp, "empty.ssa")
with open(empty, "w") as f:
    f.write("function $empty() {\n@start\n\tret\n}\n")

def run(cmd):
    t0 = time.perf_counter()
    proc = subprocess.run(cmd, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    elapsed = (time.perf_counter() - t0) * 1000
    if proc.returncode != 0:
        subprocess.run(cmd, stdout=subprocess.DEVNULL)
        raise SystemExit(f"command failed: {' '.join(cmd)}")
    return elapsed

def bench(cmd, warmup, rounds):
    # A newly built Go binary needs several runs before its first-execution
    # page faults and CPU frequency ramp stop polluting the samples.
    for _ in range(warmup):
        run(cmd)
    return statistics.median(run(cmd) for _ in range(rounds))

tools = [("qbe-go", qbe_go), ("qbe-c", qbe_c)]
floor = {label: bench([binary, "-t", target, "-o", "/dev/null", empty], 10, 25)
         for label, binary in tools}

workloads = ["sum", "mandel", "collatz", "spill1", "load2", "vararg2",
             "queen", "strspn", "tls", "ifc", "_bf99", "_bfmandel"]

print(f"QBE-Go:     {qbe_go}")
print(f"C QBE:      {qbe_c}")
print(f"Target:     {target}")
print(f"Iterations: {iters}")
print("Startup floor (empty function): " +
      "  ".join(f"{k}={v:.2f} ms" for k, v in floor.items()))
print()

rows = []
for name in workloads:
    src = os.path.join(root, "test", name + ".ssa")
    if not os.path.exists(src):
        print(f"skipping missing {src}", file=sys.stderr)
        continue
    samples = {label: [] for label, _ in tools}
    for label, binary in tools:
        for _ in range(5):
            run([binary, "-t", target, "-o", "/dev/null", src])
    for r in range(iters):
        order = tools if r % 2 == 0 else list(reversed(tools))
        for label, binary in order:
            samples[label].append(run([binary, "-t", target, "-o", "/dev/null", src]))
    med = {label: statistics.median(samples[label]) for label, _ in tools}
    gw = max(med["qbe-go"] - floor["qbe-go"], 0.001)
    cw = max(med["qbe-c"] - floor["qbe-c"], 0.001)
    rows.append((name, med["qbe-go"], med["qbe-c"], gw, cw))

if not rows:
    raise SystemExit("no workloads found under test/; run from a QBE-Go checkout")

print("Total wall time (includes process startup):")
print(f"{'workload':<12} {'qbe-go':>9} {'qbe-c':>9} {'ratio':>8}")
print(f"{'--------':<12} {'------':>9} {'-----':>9} {'-----':>8}")
for name, go, c, _, _ in rows:
    print(f"{name:<12} {go:9.2f} {c:9.2f} {go/c:7.2f}x")
print(f"median ratio: {statistics.median(go / c for _, go, c, _, _ in rows):.2f}x")
print()

# Only show adjusted work where it is comfortably above timing noise.
work_rows = [r for r in rows if min(r[3], r[4]) >= 0.50]
if work_rows:
    print("Compile work (total minus startup floor, signal > 0.50 ms):")
    print(f"{'workload':<12} {'go work':>9} {'c work':>9} {'ratio':>8}")
    print(f"{'--------':<12} {'-------':>9} {'------':>9} {'-----':>8}")
    for name, _, _, gw, cw in work_rows:
        print(f"{name:<12} {gw:9.2f} {cw:9.2f} {gw/cw:7.2f}x")
    agg = sum(r[3] for r in work_rows) / sum(r[4] for r in work_rows)
    print(f"aggregate work ratio: {agg:.2f}x")
    print()

print("Ratios are QBE-Go / C QBE; below 1.00x means QBE-Go is faster.")
print("Small files are startup-dominated; the compile-work table filters them out.")
print("_bf99 and _bfmandel are legacy non-SSA inputs; QBE-Go constructs SSA first.")
PY
