# starter-goframe/TCP Basic

[English](README.md) | [中文](README_CN.md)

One raw-TCP server whose line handler is bound by the application's
`Server` bean with `SetHandler` on `Instance.TCP`.

## What it teaches

**1. `Instance.TCP` is the native server.** The `Server` bean calls `NewInstance`,
receives it and attaches the handler; the starter binds nothing.

**2. The handler owns the connection.** It reads newline-terminated lines,
echoes them, and closes the `*gtcp.Conn` when the peer disconnects.

**3. Business errors are protocol choices.** The reserved line `fail` answers
`ERROR: refused`, showing the handler, not the starter, defines the reply.

**4. Shutdown closes the listener.** The example asserts the port is released
after the container stops.

## Configuration

```properties
spring.http.server.enabled=false
spring.goframe-tcp.api.addr=:18003
spring.goframe-tcp.api.name=goframe-tcp-example
```

## Manual testing

Terminal 1:

```bash
go run . -manual
```

Terminal 2:

```bash
nc 127.0.0.1 18003
# type: ping <Enter>  -> echo
# type: fail <Enter>  -> ERROR: refused
```

## Smoke test

```bash
./check.sh
```

The example round-trips two lines and a business error over a real TCP
connection, prints `SMOKE OK`, and the script checks the marker plus a graceful
SIGTERM stop. No external service is needed.
