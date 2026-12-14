# starter-kratos/ws basic example

[English](README.md) | [中文](README_CN.md)

## What it teaches

One configured kratos-transport WebSocket server. A required `RegisterFunc` receives the live `Server` and binds a message handler through `s.WS()`. Frames are binary and symmetric: `<4-byte little-endian uint32 messageType><JSON payload>`.

## Configuration

```properties
# Disable Go-Spring's built-in HTTP server so the kratos server owns its ports.
spring.http.server.enabled=false

spring.kratos-ws.api.addr=127.0.0.1:18301
spring.kratos-ws.api.path=/ws
spring.kratos-ws.api.name=kratos-ws-basic
spring.kratos-ws.api.register-func=apiRegister
```

## Manual testing

```bash
websocat ws://127.0.0.1:18301/ws   # send a framed message
```

`RunSmoke` supports `-manual`, which keeps the app running for interactive checks:

```bash
go run . -manual
```

## Smoke test

```bash
./check.sh
```

Builds and runs the server on 18301; the self-test connects to `/ws`, sends one framed message and checks the reply. Requires `SMOKE OK` and a released port.
