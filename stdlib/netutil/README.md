# netutil

[English](README.md) | [中文](README_CN.md)

`netutil` provides tiny network helpers for use inside the Go-Spring
framework — the local-IPv4 lookup used by registration and startup logs, and
URL credential redaction for logs, errors and labels. Not a networking
framework — no interface enumeration, CIDR matching, or address parsing
beyond `net` itself.

## Usage

```go
import "go-spring.org/stdlib/netutil"

ip := netutil.LocalIPv4()
safe := netutil.RedactURL("amqp://user:secret@127.0.0.1:5672/")
```

### API

- `LocalIPv4() string` — the first non-loopback IPv4 address of the local
  machine, or `"0.0.0.0"` when none is available. Cached after the first
  call.
- `RedactURL(raw string) string` — masks the userinfo password and
  credential-bearing query parameters in a connection URL; a comma-separated
  URL list is redacted entry by entry, and a malformed value becomes
  `"(invalid url)"`.
- `RedactURLInError(err error, raw string) error` — replaces occurrences of
  `raw` in `err`'s message with its redacted form.

## License

Apache License 2.0. See [LICENSE](../../LICENSE).
