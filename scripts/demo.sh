#!/bin/sh
# Build QBE-Go, compile the bundled hello example, and run it with cc.
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT HUP INT TERM

cc=${CC:-cc}
target=${QBE_TARGET:-arm64_apple}

echo "==> building qbe-go"
(cd "$root" && go build -o "$tmp/qbe-go" ./cmd/qbe-go)

echo "==> compiling examples/hello.ssa"
"$tmp/qbe-go" -t "$target" -o "$tmp/hello.s" "$root/examples/hello.ssa"

echo "==> assembling and linking with $cc"
"$cc" "$tmp/hello.s" -o "$tmp/hello"

echo "==> running"
"$tmp/hello"

echo
echo "generated assembly: $(wc -c < "$tmp/hello.s" | tr -d ' ') bytes"
