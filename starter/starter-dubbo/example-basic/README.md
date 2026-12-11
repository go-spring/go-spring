# starter-dubbo Example

One configured dubbo server, assembled through the `Driver` bean its `driver` key names. The
starter registers no service, so the driver registers the example's. It runs without a registry:
the smoke client dials `127.0.0.1:20000` directly.

## Features

- **Add-shape Driver**: `alphaDriver` embeds `StarterDubbo.DefaultDriver`, registers the generated
  `greet.GreetServiceHandler` on `Server.Dubbo()`, and is selected by
  `spring.dubbo.alpha.driver=dubboAlphaDriver`
- **Bean injection into the Driver**: `alphaDriver` is built with the `GreetingWord` bean injected,
  and the handler greets with that bean's word — the reply proves the injection at wiring time
- **Replace-shape Driver**: `betaDriver` calls `Config.InstanceOptions`, appends a native
  `dubbo.WithModule(...)` option, builds the instance and its server, and registers on it. It is
  assembled by the example but not served (see the limit below)
- **Triple service**: the client calls `Greet` over the `tri` protocol and checks the reply
- **Business error**: a plain error from the handler reaches the caller as a Triple business error
  (`triple_protocol.CodeBizError`, code 17) and keeps the handler's message
- **Consumer timeout**: a client built with `client.WithClientRequestTimeout(100ms)` times out on a
  handler that sleeps 500ms, with `CodeDeadlineExceeded`
- **Triple metadata**: `triple_protocol.AppendToOutgoingContext` sends `x-from`, the handler reads
  it with `FromIncomingContext` and echoes it in the reply
- **Protocol group**: the server registers under group `alpha` (`server.WithGroup`) and the client
  selects it with `client.WithGroup`

## Limit: one served server per process

dubbo-go keeps exported service definitions in process-global maps, and its internal health and
reflection services are exported by every server without a per-instance key. A second served
`${spring.dubbo.*}` entry in the same process fails at startup with `service already defined`, so
this example serves one instance. The REPLACE driver is built in `runTest` to show its assembly
path without starting a second server. The starter itself still creates one bean per entry.

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.dubbo.alpha.driver=dubboAlphaDriver
spring.dubbo.alpha.addr=127.0.0.1:20000
spring.dubbo.alpha.name=greeter-alpha
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-dubbo/example-basic
go run . -manual
```

Terminal 2, call it with a direct-dial client (group `alpha`, as the server registers it):
```go
cli, _ := client.NewClient(client.WithClientURL("127.0.0.1:20000"))
svc, _ := greet.NewGreetService(cli, client.WithGroup("alpha"))
resp, _ := svc.Greet(ctx, &greet.GreetRequest{Name: "Go-Spring"})
// -> "Hello from alpha, Go-Spring!"
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
every feature above with `gs.RunSmoke` and prints `SMOKE OK` at the end; `check.sh` requires that
marker, then verifies that port 20000 no longer accepts connections after the graceful exit. Exit
code 0 means pass. No external service is needed.
