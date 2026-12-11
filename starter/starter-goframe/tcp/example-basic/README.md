# starter-goframe/tcp Example

One goframe raw-TCP instance. It is assembled by the `Driver` bean its
`spring.goframe-tcp.api.driver` key names; the starter itself binds no handler.

## Features

- **Custom Driver**: `apiDriver` embeds `DefaultDriver` and binds a line handler on `Server.TCP()`
- **Bidirectional echo**: two lines written in one call come back in order on the same connection
- **Business error path**: the reserved line `fail` answers `ERROR: refused`
- **Graceful shutdown**: after `gs.RunSmoke` returns, the example dials the port and fails unless it
  is closed

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-goframe/tcp/example-basic
go run . -manual
```

Terminal 2:
```bash
printf 'ping\nfail\n' | nc 127.0.0.1 8003
# -> ping
# -> ERROR: refused
```

Press Ctrl+C to stop; the example then checks the listener is closed.

## Smoke Test

```bash
./check.sh
```

`check.sh` runs the example and waits for the self-test to complete; exit code 0 means pass. No
external service is needed.
