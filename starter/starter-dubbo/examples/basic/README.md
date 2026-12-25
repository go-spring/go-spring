# starter-dubbo Example

One process-level dubbo instance and one server. The instance's native config (application name and
module) comes from `conf/dubbogo.yaml`; the starter registers no service, so the `Server` bean
registers the example's. It runs without a registry: the smoke client dials `127.0.0.1:20000`
directly.

## Verification

`check.sh` runs the example in-process: one `tri` server built from
`spring.dubbo.server.alpha`, a `Server` bean named `alpha` with an injected
`GreetingWord`, and a direct-dial client. The assertions cover the reply, the
Triple business-error code, the consumer timeout, the metadata round-trip and
the protocol-group selection; the script then confirms the listener was
released.

## Features

- **Server bean**: a `StarterDubbo.Server` bean named after the entry registers the generated
  `greet.GreetServiceHandler` on the server it builds; `name` is the server entry's name
- **Bean injection into the Server bean**: the bean is built with the `GreetingWord` bean
  injected, and the handler greets with that bean's word — the reply proves the injection at
  wiring time
- **Triple service**: the client calls `Greet` over the `tri` protocol and checks the reply
- **Business error**: a plain error from the handler reaches the caller as a Triple business error
  (`triple_protocol.CodeBizError`, code 17) and keeps the handler's message
- **Consumer timeout**: a client built with `client.WithClientRequestTimeout(100ms)` times out on a
  handler that sleeps 500ms, with `CodeDeadlineExceeded`
- **Triple metadata**: `triple_protocol.AppendToOutgoingContext` sends `x-from`, the handler reads
  it with `FromIncomingContext` and echoes it in the reply
- **Protocol group**: the server registers under group `alpha` (`server.WithGroup`) and the client
  selects it with `client.WithGroup`

## Limit: one served server per protocol kind

dubbo-go keeps exported service definitions in process-global maps keyed by protocol kind, and its
internal health and reflection services are exported by every server without a per-server key. A
second served server on the same protocol kind fails at startup with `service already defined`;
servers on different kinds (`tri` + `dubbo`) can coexist. This example serves one `tri` server.

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.dubbo.global.config-file=conf/dubbogo.yaml
spring.dubbo.server.alpha.addr=127.0.0.1:20000
spring.dubbo.server.alpha.protocol=tri
```

`conf/dubbogo.yaml`:

```yaml
dubbo:
  application:
    name: greeter-alpha
    module: examples/basic
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-dubbo/examples/basic
go run . -manual
```

Terminal 2, call it with a direct-dial reference (group `alpha`, as the server registers it).
A separate program has no container, so it builds its own client; in-app code injects the
starter's `*client.Client` and only adds the reference:

```go
svc, _ := greet.NewGreetService(cli,
    client.WithURL("127.0.0.1:20000"),
    client.WithGroup("alpha"))
resp, _ := svc.Greet(ctx, &greet.GreetRequest{Name: "Go-Spring"})
// -> "Hello from alpha, Go-Spring!"
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
every feature above with `smoke.Main` and prints `SMOKE OK` at the end; `check.sh` requires that
marker, then verifies that port 20000 no longer accepts connections after the graceful exit. Exit
code 0 means pass. No external service is needed.
