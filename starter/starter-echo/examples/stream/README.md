# starter-echo Example

[English](README.md) | [中文](README_CN.md)

One instance serving a server-sent-events stream with echo's native streaming primitives. `GET
/ticks` emits N events, one at a time, then ends the response. The starter only owns the listener
— and its write timeout bounds the whole response, which is why this instance raises it.

## Verification

`check.sh` runs the example in-process and the example asserts the stream from the outside: five
requested events arrive in order and the stream then ends; the first event arrives long before
the last one is due (events are flushed as they are produced, not buffered); the default is three
events; `count=11` is rejected with 400 before any event is written. `check.sh` requires the
`SMOKE OK` marker, then confirms the listener was released.

## Features

- **SSE route**: `GET /ticks?count=N` answers `text/event-stream` and emits
  `event: tick` / `data: {"seq":i,"tick":"tick-i"}` for `i` in `0..N-1`
- **Flushed per event**: each event is written and flushed as it is produced, 50ms apart
- **Bounded input**: `count` defaults to 3; outside `1..10` is a 400 JSON error
- **Larger write timeout**: `spring.echo.api.write-timeout=60s` on this instance

## The write timeout is the stream's length

A server-sent-events response is one HTTP/1.1 chunked response that stays open until the
handler returns. `http.Server.WriteTimeout` is measured from the start of the request to the end
of the response, so the starter's default of `5s` cuts any stream longer than that off
mid-response. A streaming instance raises the key for itself:

```properties
spring.echo.api.addr=127.0.0.1:8043
spring.echo.api.driver=api
spring.echo.api.write-timeout=60s
```

It is a property of the listener, so it is server-wide: pick the longest stream this instance is
meant to serve.

## How the stream is written

This echo has no `c.SSEvent`, and `c.Stream` copies a ready-made `io.Reader` into the response
without flushing between reads — the client would see the whole stream at once, when the handler
ends. So the handler writes the SSE frame itself and flushes it through `c.Response()`:

```go
res := c.Response()
res.Header().Set(echo.HeaderContentType, "text/event-stream")
res.WriteHeader(http.StatusOK)
for i := 0; i < count; i++ {
	time.Sleep(tickInterval)
	fmt.Fprintf(res, "event: tick\ndata: %s\n\n", data)
	res.Flush()
}
```

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.echo.api.addr=127.0.0.1:8043
spring.echo.api.driver=api
spring.echo.api.write-timeout=60s
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-echo/examples/stream
go run . -manual
```

Terminal 2, run verification commands:
```bash
curl -i 'http://127.0.0.1:8043/ticks?count=5'
# -> 200, Content-Type: text/event-stream, five events arriving one by one, then the response ends:
# event: tick
# data: {"seq":0,"tick":"tick-0"}

curl -i 'http://127.0.0.1:8043/ticks?count=11'
# -> 400, {"error":"count must be 1..10"}
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
every feature above with `gs.RunSmoke` and prints `SMOKE OK` at the end; `check.sh` requires that
marker, then verifies that port 8043 no longer accepts connections after the graceful exit. Exit
code 0 means pass. No external service is needed.
