# starter-dubbo Example: Consumer Filter

The consumer-side counterpart of `examples/provider-filter`. One process serves a
classic-Dubbo provider and consumes it through the starter's process-level
`*client.Client`, with a custom **consumer filter** in between.

The filter is registered with dubbo-go's own `extension.SetFilter`, built from a
bean the container injected, and selected by `consumer.filter` in the native
file. The starter adds no wrapper. The filter-setup bean is wired before the
reference is dialed, which is the timing a consumer filter needs: dubbo-go
builds the reference filter chain during `Dial`.

No registry is involved: the reference dials `127.0.0.1:20007` directly.

## Verification

The example serves a classic-Dubbo provider and consumes it through the
starter's `*client.Client`; the assertion reads the bean the consumer filter
mutated, so a filter that never ran (or ran on another instance) fails.
`check.sh` also confirms the direct-dial call succeeds and the port is released.

## Features

- **Code registers, config selects**: the application calls
  `extension.SetFilter("gate", ...)`; `conf/dubbogo.yaml` selects it with
  `consumer.filter: gate`.
- **Injected dependency**: the filter factory closes over a `*gate` bean built
  by the container. The assertion reads the same bean the filter mutated, so a
  filter that never ran (or ran on a different instance) fails.
- **The starter's `*client.Client`**: the typed reference depends on the client
  bean the starter builds from the native file, then dials once and shares the
  connection.
- **Consumer filter timing**: registration happens in a bean the reference
  depends on, before `Dial` builds the filter chain. A provider filter instead
  registers before `Serve`; see `examples/provider-filter`.

## Direct-dial caveat

A direct-URL reference connects **during `Dial`**, and dubbo-go panics if the
peer is not reachable (it builds an invoker chain over a nil invoker). The
runner therefore waits for the listener before dialing. A registry-backed
reference does not have this constraint: `Dial` only creates the directory, and
providers may appear later.

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.dubbo.global.config-file=conf/dubbogo.yaml
spring.dubbo.server.api.addr=127.0.0.1:20007
spring.dubbo.server.api.driver=api
spring.dubbo.server.api.protocol=dubbo
```

`conf/dubbogo.yaml`:

```yaml
dubbo:
  application:
    name: greeter-client-filter
    module: examples/client-filter
  consumer:
    filter: gate
    check: false
    retries: 0
```

`check: false` is required because the reference is dialed before this process
starts serving; `retries: 0` keeps the failure report immediate.

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The
runner calls `Echo`, asserts both the reply and the filter's record, prints
`SMOKE OK`, and sends SIGTERM; `check.sh` requires that marker and verifies that
port 20007 no longer accepts connections after the graceful exit. No external
service is needed.
