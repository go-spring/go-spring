# starter-goframe/ws Example

One goframe WebSocket instance. It is assembled by the `Driver` bean its
`spring.goframe-ws.api.driver` key names; the starter itself binds no route.

## Features

- **Custom Driver**: `apiDriver` embeds `DefaultDriver` and binds `/echo` on `Server.WS()`
- **Message round-trip**: two text frames sent in a row on one connection are echoed back in order
- **Graceful shutdown**: the goframe server is shut down through the Go-Spring lifecycle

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
