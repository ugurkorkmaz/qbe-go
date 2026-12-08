#!/bin/sh
# Compare the __TEXT object size emitted by QBE-Go and the C QBE reference
# backend for a set of stable test workloads.
#
# Requires: cc, size (macOS), and the C QBE binary on PATH or via QBE=...
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT HUP INT TERM

cc=${CC:-cc}
qbe=${QBE:-$(command -v qbe || true)}
case $(uname -s) in
Darwin) default_target=arm64_apple ;;
*) default_target=arm64 ;;
esac
target=${QBE_TARGET:-$default_target}

if [ -z "$qbe" ] || [ ! -x "$qbe" ]; then
	echo "qbe reference binary not found; set QBE=/path/to/qbe" >&2
	exit 1
fi

echo "==> building qbe-go"
(cd "$root" && go build -o "$tmp/qbe-go" ./cmd/qbe-go)

text_size() {
	obj=$1
	if [ "$(uname -s)" = Darwin ]; then
		# Apple otool/size prints a decimal size for __TEXT,__text.
		size -m "$obj" 2>/dev/null |
			awk '/__TEXT, __text/ { print $NF; exit }'
	else
		# GNU size -A prints Name Size Addr; .text is the first row.
		size -A "$obj" 2>/dev/null |
			awk '$1 == ".text" { print $2; exit }'
	fi
}

workloads="sum mandel collatz spill1 tls strspn load2 load3 ldbits ifc queen vararg2"

printf '%-10s %10s %10s %10s\n' workload qbe-go qbe-c delta
printf '%-10s %10s %10s %10s\n' -------- ------ ----- ----------
for name in $workloads; do
	src="$root/test/$name.ssa"
	goasm="$tmp/$name.go.s"
	qbeasm="$tmp/$name.qbe.s"
	goobj="$tmp/$name.go.o"
	qbeobj="$tmp/$name.qbe.o"

	"$tmp/qbe-go" -t "$target" -o "$goasm" "$src"
	"$qbe" -t "$target" -o "$qbeasm" "$src"
	"$cc" -c "$goasm" -o "$goobj"
	"$cc" -c "$qbeasm" -o "$qbeobj"

	go_size=$(text_size "$goobj")
	qbe_size=$(text_size "$qbeobj")
	printf '%-10s %10s B %10s B %+10s\n' \
		"$name" "$go_size" "$qbe_size" "$((go_size - qbe_size))"
done

echo
echo "Positive delta means QBE-Go is larger; negative means it is smaller."
if [ "$(uname -s)" = Darwin ]; then
	echo "Sizes are decimal bytes from the object's __TEXT,__text section."
else
	echo "Sizes are decimal bytes from the object's .text section."
fi
