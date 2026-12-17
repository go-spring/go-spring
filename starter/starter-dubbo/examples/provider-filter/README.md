# starter-dubbo Example: Plugin

One process-level dubbo instance, one classic-Dubbo server, and one custom
provider filter. The example answers a design question: **does dubbo-go's
extension mechanism need a Go-Spring-specific seam?** It does not.

The filter is registered through dubbo-go's own `extension.SetFilter` inside the
`Driver`, built from a bean the container injected, and selected by name
from the native `dubbogo.yaml`. The starter adds no wrapper on top.

No registry is involved: the smoke client dials `127.0.0.1:20002` directly.

## Verification

The assertion reads the bean the provider filter mutated, so a filter that
never ran (or ran on another instance) fails. The classic-Dubbo direct call
proves the chain built at `Serve` time resolved the name from `provider.filter`;
`check.sh` also confirms the port is released.

## Features

- **Code registers, config selects**: the application calls
  `extension.SetFilter("gate", ...)`; `conf/dubbogo.yaml` selects it with
  `provider.filter: gate`. The name is the whole contract between the two.
- **Injected dependency**: the filter factory closes over a `*gate` bean built
  by the container. The smoke assertion reads the same bean the filter mutated,
  so a filter that never ran (or ran on a different instance) fails the test.
- **Registration timing**: `Driver` runs after the container built its
  beans and before `Serve`. dubbo-go builds the provider filter chain at Export
  time (`Serve`), so the name is resolvable when the chain is built.
- **Classic Dubbo protocol**: no IDL or code generation; dubbo-go reflects over
  the provider's exported methods.

## Which plugins can take injected dependencies

| Plugin kind | Resolved when | Register from |
| --- | --- | --- |
| filter, cluster, load balance, router | per call / Export | `Driver` or any bean constructor; can capture injected beans |
| registry, config center, metadata report, otel exporter, logger | while `dubbo.NewInstance` builds the instance | package `init()`; no injected dependencies |

The second group is resolved before the container finishes its own startup, so a
Go-Spring-specific seam could not create the beans earlier either. `init()` is
dubbo-go's documented path for it.

## Watch out

`provider.filter` **replaces** the default provider filter list
(`echo,token,accesslog,tps,generic_service,execute,pshutdown`); it does not
append. List the built-ins you still want in the same value if you rely on them.

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.dubbo.global.config-file=conf/dubbogo.yaml
spring.dubbo.server.api.addr=127.0.0.1:20002
spring.dubbo.server.api.driver=api
spring.dubbo.server.api.protocol=dubbo
```

`conf/dubbogo.yaml`:

```yaml
dubbo:
  application:
    name: greeter-filter
    module: examples/provider-filter
  provider:
    filter: gate
```

## Smoke Test

```bash
./check.sh
```

`check.sh` builds and runs the example through `scripts/smoke/lib.sh`. The
example calls `Echo`, asserts both the reply and the filter's record, and prints
`SMOKE OK`; `check.sh` requires that marker, then verifies that port 20002 no
longer accepts connections after the graceful exit. Exit code 0 means pass. No
external service is needed.
