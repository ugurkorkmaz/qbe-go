# Hare integration

This suite feeds real QBE IR from the [Hare] compiler (`harec`) through
QBE-Go, links the result with a C driver, and runs it. It covers integer
functions, loops, and QBE 1.3 sub-word return types.

`HAREC` must point to a `harec` binary:

```sh
HAREC=/path/to/harec/.bin/harec go test -count=1 ./test/harec -v
```

CI builds pinned harec commit `2a2e6f3559af6b0f187455a1b74fada2c84730ba` on
Linux AMD64 and ARM64. To run Hare's own full suite through the QBE-Go CLI:

```sh
go build -o /tmp/qbe-go ./cmd/qbe-go
make -C /path/to/harec check QBE=/tmp/qbe-go
```

[Hare]: https://harelang.org
