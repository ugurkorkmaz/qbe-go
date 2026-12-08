# Hello-world HTTP server in QBE IR

This is a minimal HTTP server written directly in QBE IR, with no C frontend.
QBE-Go compiles it to assembly, and the platform C compiler links it against
libc.

It listens on **TCP port 8080** and answers every request with:

```text
HTTP/1.1 200 OK
Content-Length: 14
Connection: close

Hello, world!
```

## macOS ARM64

```sh
go build -o /tmp/qbe-go ./cmd/qbe-go
/tmp/qbe-go -t arm64_apple -o /tmp/httpserver.s \
  examples/httpserver/httpserver_apple.ssa
cc /tmp/httpserver.s -o /tmp/httpserver
/tmp/httpserver
```

Then, in another terminal:

```sh
curl http://127.0.0.1:8080/
```

## Linux ARM64 / AMD64

The only difference is the BSD vs. Linux `sockaddr_in` layout: BSD has
`sin_len` before `sin_family`, while Linux starts with the 16-bit family.

```sh
go build -o /tmp/qbe-go ./cmd/qbe-go
/tmp/qbe-go -t arm64 -o /tmp/httpserver.s \
  examples/httpserver/httpserver_linux.ssa
cc /tmp/httpserver.s -o /tmp/httpserver
/tmp/httpserver
```

Use `-t amd64` instead of `-t arm64` for Linux x86-64.

## Notes

- This is deliberately a backend demo, not a production HTTP server.
- It handles one request per connection, sends a fixed response, and closes.
- It uses libc `socket`, `bind`, `listen`, `accept`, `read`, `write`, and
  `close`; no external libraries are linked.
- The fixed response length is 72 bytes. Update both the response and the
  `write` length together if you change it.
- Port 8080 is hard-coded in the `sockaddr_in` data object.
- The server does not install `SO_REUSEADDR`; wait for the socket to leave
  `TIME_WAIT` before restarting immediately.
