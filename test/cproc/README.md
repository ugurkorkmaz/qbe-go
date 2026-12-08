# cproc integration

This optional suite compiles C with [cproc], feeds the resulting QBE IR through
QBE-Go, then assembles, links, and runs the program. It validates real QBE
output rather than handwritten corpus inputs.

`CPROC` must point to a `cproc` binary, with `cproc-qbe` in the same directory.
The tests are Linux-only because cproc's configure script does not support
macOS hosts.

Build cproc from a checkout:

```sh
cd /path/to/cproc
./configure --with-qbe=qbe
make
CPROC=/path/to/cproc/cproc CPROC_SOURCE=/path/to/cproc \
  go test -count=1 ./test/cproc -v
```

`CPROC_SOURCE` is optional; when set, the suite also compiles cproc's golden
`.qbe` outputs as a parser and backend compatibility corpus.

CI pins cproc commit `d1c53ddf56571573a7025324c8dd5c6d547a4d1f`.

[cproc]: https://github.com/michaelforney/cproc
