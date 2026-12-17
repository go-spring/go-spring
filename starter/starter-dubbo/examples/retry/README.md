# starter-dubbo Retry Example

dubbo-go's default **failover** cluster re-issues a failed call. The retry budget is a client
option; this example shows both a retried success and a disabled retry against the same failing
handler.

[English](README.md) | [中文](README_CN.md)

## What it teaches

**1. `retries` is the number of re-issues, not attempts.** With `retries=2` a call is attempted
three times; with `retries=0` it is attempted once. It is a reference option, set when the
reference is dialed:

```go
svc, _ := greet.NewGreetService(cli,
    client.WithURL("127.0.0.1:20003"),
    client.WithRetries(2),   // 3 attempts
)
```

The per-call `client.WithCallRetries(n)` overrides it for one call; it survives Triple's attachment
handling, unlike the per-call timeout (see below).

**2. Failover retries only non-business errors.** A plain Go error from a handler is mapped to the
Triple business code `CodeBizError` (17), and failover returns it immediately. The handler here
returns `triple_protocol.NewError(triple_protocol.CodeUnavailable, ...)` for its first two
attempts, which is what makes them retryable:

```go
return nil, triple_protocol.NewError(triple_protocol.CodeUnavailable,
    errors.New("flaky failure"))
```

**3. The per-call timeout is URL-driven.** Triple's `parseAttachments` copies the URL timeout over
the invocation attachment, so `client.WithCallRequestTimeout` does not reliably shorten one call.
This example does not use it: it only exercises the retry budget.

## What the self-test asserts

- with `WithRetries(2)`, `Greet("flaky")` succeeds, and the server saw exactly **3** attempts;
- with `WithRetries(0)` and the counter reset, the same `flaky` call returns
  `CodeUnavailable`, and the server saw exactly **1** attempt.

Retry must only be used on idempotent calls — the example's `Greet` is a read.

## Layout

- `idl/proto`: the generated Triple service
- `main.go`: the counting handler, the two clients and the self-test
- `conf/app.properties`: the global and server entries

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.dubbo.server.retry.addr=127.0.0.1:20003
spring.dubbo.server.retry.driver=api
spring.dubbo.server.retry.protocol=tri
spring.dubbo.global.config-file=conf/dubbogo.yaml
```

## Manual Testing

Terminal 1, start the service and keep it running:
```bash
cd starter/starter-dubbo/examples/retry
go run . -manual
```

Terminal 2, call `Greet` with `name=flaky` using a reference dialed with
`client.WithRetries(2)`: the call succeeds after three server-side attempts. Dial the same
reference with `client.WithRetries(0)` and reset the service to see the first failure returned.

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The example self-asserts
both retry budgets with `gs.RunSmoke` and prints `SMOKE OK` at the end; `check.sh` requires that
marker, then verifies that port 20003 no longer accepts connections after the graceful exit. Exit
code 0 means pass. No external service is needed.
