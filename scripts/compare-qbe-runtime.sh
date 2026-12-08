#!/bin/sh
# Compare execution time and output of QBE-Go and C QBE generated binaries.
#
# Requires: go, python3, cc, and the C QBE binary on PATH or via QBE=...
# QBE_RUNTIME_ITERS controls measured runs per executable (default 5).
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT HUP INT TERM

cc=${CC:-cc}
qbe=${QBE:-$(command -v qbe || true)}
python=${PYTHON:-python3}
iters=${QBE_RUNTIME_ITERS:-5}
case $(uname -s) in
Darwin) default_target=arm64_apple ;;
*) default_target=arm64 ;;
esac
target=${QBE_TARGET:-$default_target}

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

echo "==> compiling and running workloads"
"$python" - "$tmp/qbe-go" "$qbe" "$root" "$tmp" "$target" "$iters" "$cc" <<'PY'
import os
import resource
import statistics
import subprocess
import sys
import time

qbe_go, qbe_c, root, tmp, target, iters, cc = sys.argv[1:]
iters = int(iters)

workloads = ["queen", "mandel", "collatz", "vararg2", "tls", "_bf99", "_bfmandel"]


def run(cmd, timeout=60):
    before = resource.getrusage(resource.RUSAGE_CHILDREN)
    t0 = time.perf_counter()
    proc = subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                          timeout=timeout)
    wall = (time.perf_counter() - t0) * 1000
    after = resource.getrusage(resource.RUSAGE_CHILDREN)
    cpu = ((after.ru_utime - before.ru_utime) +
           (after.ru_stime - before.ru_stime)) * 1000
    if proc.returncode != 0:
        sys.stderr.write(proc.stderr.decode(errors="replace"))
        raise SystemExit(f"command failed ({proc.returncode}): {' '.join(cmd)}")
    return cpu, wall, proc.stdout


def extract_section(text, what):
    out = []
    on = False
    for line in text.splitlines():
        stripped = line.strip()
        if stripped.startswith("# >>> " + what):
            on = True
            continue
        if stripped.startswith("# <<<"):
            on = False
            continue
        if on:
            out.append(line[2:] if line.startswith("# ") else line)
    return "\n".join(out).rstrip("\n")


print(f"QBE-Go:     {qbe_go}")
print(f"C QBE:      {qbe_c}")
print(f"Target:     {target}")
print(f"Iterations: {iters}")
print()
print(f"{'workload':<12} {'go cpu':>10} {'c cpu':>10} {'ratio':>8} "
      f"{'output':>18}")
print(f"{'--------':<12} {'------':>10} {'-----':>10} {'-----':>8} "
      f"{'------':>18}")

ratios = []
for name in workloads:
    src = os.path.join(root, "test", name + ".ssa")
    if not os.path.exists(src):
        print(f"skipping missing {src}", file=sys.stderr)
        continue
    text = open(src).read()
    driver = extract_section(text, "driver")

    go_asm = os.path.join(tmp, name + ".go.s")
    c_asm = os.path.join(tmp, name + ".c.s")
    go_exe = os.path.join(tmp, name + ".go")
    c_exe = os.path.join(tmp, name + ".c")

    subprocess.run([qbe_go, "-t", target, "-o", go_asm, src], check=True)
    subprocess.run([qbe_c, "-t", target, "-o", c_asm, src], check=True)

    # C QBE's ELF output uses direct page relocations for external symbols,
    # so link both executables as non-PIE on Linux. On Mach-O the default
    # PIE link works for both backends.
    ldflags = ["-no-pie"] if sys.platform.startswith("linux") else []
    link_go = [cc] + ldflags + ["-o", go_exe, go_asm]
    link_c = [cc] + ldflags + ["-o", c_exe, c_asm]
    if driver:
        driver_path = os.path.join(tmp, name + ".driver.c")
        with open(driver_path, "w") as f:
            f.write(driver + "\n")
        link_go.append(driver_path)
        link_c.append(driver_path)
    subprocess.run(link_go, check=True)
    subprocess.run(link_c, check=True)

    # Warm up caches and the dynamic loader before measuring.
    run([go_exe])
    run([c_exe])

    times = {"go": [], "c": []}
    output = {}
    for r in range(iters):
        order = ("go", "c") if r % 2 == 0 else ("c", "go")
        for label in order:
            exe = go_exe if label == "go" else c_exe
            elapsed, _, out = run([exe])
            times[label].append(elapsed)
            if label not in output:
                output[label] = out
            elif output[label] != out:
                raise SystemExit(f"{name}: {label} produced different output")

    if output["go"] != output["c"]:
        raise SystemExit(f"{name}: QBE-Go and C QBE output differ")

    g = statistics.median(times["go"])
    c = statistics.median(times["c"])
    if min(g, c) >= 1.0:
        ratios.append(g / c)
    match = "match" if output["go"] == output["c"] else "DIFF"
    print(f"{name:<12} {g:8.2f} ms {c:8.2f} ms {g/c:7.2f}x "
          f"{match + ' ' + str(len(output['go'])) + ' B':>18}")

print()
if ratios:
    print(f"median CPU ratio (>= 1 ms): {statistics.median(ratios):.2f}x")
print("Ratios are QBE-Go / C QBE; below 1.00x means QBE-Go is faster.")
print("Times are child-process CPU time; rows below 1 ms are startup-dominated.")
PY
