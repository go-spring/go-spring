# starter-go-zero/rest Streaming Example

[English](README.md) | [中文](README_CN.md)

Serves three server-sent events through the standard `http.Flusher`. Streaming
needs no starter feature: the `RegisterFunc` owns the route, and go-zero's native
timeout handler already bypasses requests carrying
`Accept: text/event-stream`, so the configured `Timeout` does not cut the stream.

## What it teaches

**1. `http.Flusher` is enough.** The handler writes `data: ...` lines and calls
`Flush` after each one; go-zero's timeout wrapper forwards `Flush` to the
underlying writer.

**2. The native timeout handler knows SSE.** `conf/api.yaml` sets
`Timeout: 2000`, yet the stream runs for ~200ms per connection without being cut,
because the request carries the SSE accept header.

**3. The self-test proves streaming, not buffering.** It records arrival times of
the three events and requires at least 150ms between the first and the last. A
buffered response would deliver all three at once.

## Smoke test

```bash
./check.sh
```

The example self-asserts the order and the arrival spread and prints
`SMOKE OK`; no external service is needed.
