# starter-goframe/ws Example

One goframe WebSocket instance served by a single `RegisterFunc` bean. The bean receives the
instance name and binds the example's route on `Server.WS()`, the raw `*ghttp.Server`; the
starter owns the listener and lifecycle. A single `RegisterFunc` bean serves the only instance,
so the entry needs no `register-func` key.

## Features

- **`RegisterFunc`**: the bean binds `/echo` on `Server.WS()`
- **Message round-trip**: two text frames sent in a row on one connection are echoed back in order
- **Graceful shutdown**: the goframe server is shut down through the Go-Spring lifecycle
- **No bean, no server**: without a `RegisterFunc` bean the starter creates no server

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-goframe/ws/example-basic
go run . -manual
```

Terminal 2:
```bash
websocat ws://127.0.0.1:8002/echo
# type ping, receive ping; type pong, receive pong
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for the self-test to complete; exit code 0 means pass. No
external service is needed.
