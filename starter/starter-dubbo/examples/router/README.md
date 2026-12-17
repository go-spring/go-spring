# starter-dubbo Example: Condition Router

One process registers a classic-Dubbo provider into ZooKeeper and consumes it
back through the same registry, so the routing chain has a real invoker to
filter. The rule lives in dubbo-go's config center, not in the native file and
not in Go-Spring config.

The rule is:

```
configVersion v3.1, scope service, force true
method=Blocked  =>  host!=127.0.0.1
```

The only provider is on `127.0.0.1`, so:

- `Echo` is untouched (the rule's from-condition names `Blocked` only) and
  succeeds.
- `Blocked` matches the rule, is routed to an empty set, and fails with
  "No provider available".

That pair is the assertion: the router is active and filters, rather than being
ignored.

## Verification

`check.sh` seeds the rule and the config-center startup key into ZooKeeper.
The example then asserts the pair: `Echo` is untouched and succeeds while
`Blocked` is routed to an empty set and fails. Both hold only if the rule was
applied, and the provider is reached through the registry.

## Features

- **Condition router**: configured by dubbo-go, read dynamically from the config
  center under `<interface>::.condition-router`. No starter API, no Go-Spring
  key.
- **One ZooKeeper, two roles**: the registry supplies invokers; the config
  center supplies the rule.
- **Classic Dubbo protocol**: no IDL or code generation; the reference must ask
  for `dubbo` (`client.WithProtocolDubbo`) because the client defaults to triple.
- **Self-asserting**: the example prints `SMOKE OK` only after both the allowed
  and the filtered call produced their expected outcomes.

## Rule payload

`conf/rule.json`, seeded by `check.sh`. It is one-line JSON, valid YAML, so
`zkCli` can write it without multi-line quoting:

```json
{"configVersion":"v3.1","scope":"service","key":"com.example.EchoService","force":true,"enabled":true,"runtime":true,"conditions":[{"from":{"match":"method=Blocked"},"to":[{"match":"host!=127.0.0.1","weight":100}]}]}
```

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.dubbo.global.config-file=conf/dubbogo.yaml
spring.dubbo.server.api.addr=127.0.0.1:20006
spring.dubbo.server.api.driver=api
spring.dubbo.server.api.protocol=dubbo
```

`conf/dubbogo.yaml`:

```yaml
dubbo:
  application:
    name: greeter-router
    module: examples/router
  registries:
    zk:
      protocol: zookeeper
      address: 127.0.0.1:2181
  config-center:
    protocol: zookeeper
    address: 127.0.0.1:2181
    data-id: router.json
    file-extension: json
    group: dubbo
    namespace: dubbo
  consumer:
    request-timeout: 3s
    retries: 0
```

`retries: 0` matters: with failover retries the blocked call would be retried
before it reports the routing failure.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts ZooKeeper, seeds `router.json` (the startup key, empty) and the
rule node, runs the example, and requires both `SMOKE OK` and the
`Blocked filtered:` line. The compose project is torn down on exit. Skipped
gracefully without docker.
