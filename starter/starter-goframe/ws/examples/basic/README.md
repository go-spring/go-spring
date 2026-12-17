# starter-goframe/WebSocket Basic

[English](README.md) | [中文](README_CN.md)

One WebSocket server whose echo route is mounted by the application's
`Driver` on the native `*ghttp.Server`.

## What it teaches

**1. `Server.WS()` is the native server.** It is the same `*ghttp.Server` the
http sibling uses, reached through the ws key family.

**2. The Driver owns the upgrade.** `BindHandler("/echo", ...)` calls
`r.WebSocket()` and echoes frames until the peer disconnects.

**3. The connection stays open.** Two frames are round-tripped on one
connection, proving the handler keeps reading rather than replying once.

**4. Shutdown releases the listener.** The example asserts the port is closed
after the container stops.

## Configuration

```properties
spring.http.server.enabled=false
spring.goframe-ws.api.addr=:18002
spring.goframe-ws.api.driver=api
spring.goframe-ws.api.name=goframe-ws-example
```

The `name` is shared with the http sub-package: both build `*ghttp.Server`, so
it must be unique among all goframe HTTP servers in the process.

## Manual testing

Terminal 1:

```bash
go run . -manual
```

Terminal 2:

```bash
websocat ws://127.0.0.1:18002/echo
# type: ping <Enter>  -> ping
```

## Smoke test

```bash
./check.sh
```

The example round-trips two frames with a real WebSocket client, prints
`SMOKE OK`, and the script checks the marker plus a graceful SIGTERM stop. No
external service is needed.
