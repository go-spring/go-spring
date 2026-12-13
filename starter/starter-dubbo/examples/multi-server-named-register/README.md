# starter-dubbo Multi-Server Example

One process-level dubbo instance serving **two servers on different protocols**: a `tri` server
exporting the generated Triple service, and a classic `dubbo` server exporting a non-IDL
`EchoService` on the same method-reflection path a Java consumer uses. Both are beans of the same
instance, so they share the application identity and every native capability the instance carries.

[English](README.md) | [中文](README_CN.md)

## Verification

Same two servers, but each entry names its own `RegisterFunc` bean via
`register-func`. The example asserts both calls succeed and `check.sh` confirms
both ports are released, proving the per-entry explicit selection works.

## What it teaches

**1. The starter's unit is the server, not the instance.** `spring.dubbo.server.<name>` creates one
`gs.Server` per entry, all built on the single instance configured by `spring.dubbo.global`. Each
entry names the `RegisterFunc` bean that registers its services — explicit config, no bean-naming
convention:

```properties
spring.dubbo.server.tri.register-func=triRegister
spring.dubbo.server.dubbo.register-func=dubboRegister
```

```go
gs.Provide(func() StarterDubbo.RegisterFunc { /* register the triple service */ }).Name("triRegister")
gs.Provide(func() StarterDubbo.RegisterFunc { /* register EchoService */ }).Name("dubboRegister")
```

A single bean can also serve every server when its function dispatches on the `name` argument; the
two shapes differ only in that an entry leaves `register-func` out. With several `RegisterFunc`
beans an empty key is an ambiguity error, which is why this example names both.

**2. Different protocol kinds are what lets them coexist.** dubbo-go exports its internal health and
reflection services into process-global maps keyed by the protocol kind, so a second server on the
same kind fails with `service already defined`. `tri` + `dubbo` use different keys, so both serve.

**3. Protocol tuning is native config too.** The tri server's 4KiB receive limit lives in the
file's `protocols.tri.triple` block; the entry only supplies `addr`. The self-test sends an 8KiB
request and expects `ResourceExhausted` on tri while the dubbo server keeps working.

**4. Classic Dubbo needs no generator.** `EchoProvider` is an ordinary Go struct: dubbo-go reflects
over its exported methods, `Reference()` pins the interface name, and the consumer dials that name
through a dubbo-protocol client. This is the path cross-language consumers use.

## Layout

- `idl/proto`: the generated Triple service used by the `tri` server
- `main.go`: the two named `RegisterFunc` beans, both providers and the self-test
- `conf/app.properties`: one global block and two server entries

## Configuration

```properties
spring.http.server.enabled=false

spring.dubbo.global.config-file=conf/dubbogo.yaml

spring.dubbo.server.tri.addr=127.0.0.1:20000
spring.dubbo.server.tri.protocol=tri
spring.dubbo.server.tri.register-func=triRegister
spring.dubbo.server.dubbo.addr=127.0.0.1:20001
spring.dubbo.server.dubbo.protocol=dubbo
spring.dubbo.server.dubbo.register-func=dubboRegister
```

`conf/dubbogo.yaml` tunes the tri protocol (the 4KiB limit the self-test asserts) while the entry
still supplies its endpoint:

```yaml
dubbo:
  application:
    name: multi-server
  protocols:
    tri:
      name: tri
      triple:
        max-server-recv-msg-size: 4KiB
```

Both clients dial their server directly, so no registry is involved.

## Manual Testing

Terminal 1, start the process and keep it running:

```bash
cd starter/starter-dubbo/examples/multi-server-named-register
go run . -manual
```

Terminal 2, call the Triple server (a separate program builds its own client; in-app
code injects the starter's `*client.Client`):

```go
svc, _ := greet.NewGreetService(cli, client.WithURL("127.0.0.1:20000"))
resp, _ := svc.Greet(ctx, &greet.GreetRequest{Name: "multi"})
// -> "tri: Hello, multi!"
```

and the classic Dubbo server:

```go
conn, _ := cli.Dial("com.example.EchoService",
    client.WithURL("dubbo://127.0.0.1:20001"),
    client.WithProtocolDubbo(),
)
var reply string
_ = conn.CallUnary(ctx, []any{"multi"}, &reply, "Echo")
// -> "dubbo: Hello, multi!"
```

Press Ctrl+C to stop after verification.

## Smoke Test

```bash
./check.sh
```

The example self-asserts both calls with `gs.RunSmoke` and prints `SMOKE OK`; `check.sh` requires
the marker, then verifies that ports 20000 and 20001 no longer accept connections after the
graceful exit. No external service is needed.
