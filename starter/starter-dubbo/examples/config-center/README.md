# starter-dubbo Example: Config Center

One process-level dubbo instance, one classic-Dubbo server, and a provider
default that exists **only** in dubbo-go's config center. The example shows how
the two configuration systems stay apart:

- **Go-Spring** owns which servers exist and their endpoints
  (`spring.dubbo.server.*`).
- **dubbo-go** owns the instance and the RPC-level provider/consumer defaults.
  Its `config-center:` block pulls a key from ZooKeeper during
  `dubbo.NewInstance` and unmarshals it over `conf/dubbogo.yaml`.

The service's `group` is in neither the file nor the code: `check.sh` seeds it
into ZooKeeper. The exported service URL and the successful direct call prove
the override reached the server.

## Verification

`check.sh` seeds the service group into ZooKeeper and then runs the example. It
asserts both the direct call and the exported service URL: `group=center-group`
appears there only if the config-center override reached the server the starter
built.

## Features

- **Config center**: `config-center:` in the native file; the center wins over
  the same key in the file, exactly as dubbo-go documents it.
- **One effective source**: the starter builds each server from the live
  `InstanceOptions` the instance initialized, so overrides applied by the center
  (or by a config-center-provided file) are visible to the server. Servers do
  not re-parse the file on their own.
- **Classic Dubbo protocol**: no IDL or code generation; dubbo-go reflects over
  the exported methods.
- **No registry**: the smoke client dials `127.0.0.1:20005` directly.

## Why ZooKeeper and a one-line JSON payload

ZooKeeper's config-center path is
`/dubbo/config/<group>/<data-id>`, and `zkCli` is awkward with multi-line
values. The seeded payload is one-line JSON with `file-extension: json`; JSON is
also valid YAML, so the same trick works with the default YAML parser.

## What the center supplies

`conf/center.json` (seeded by `check.sh`):

```json
{"dubbo":{"provider":{"services":{"com.example.EchoService":{"interface":"com.example.EchoService","group":"center-group"}}}}}
```

The provider registers under `center-group` only because the center supplied it;
the consumer selects the same group. `check.sh` additionally greps the exported
service URL for `group=center-group`.

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.dubbo.global.config-file=conf/dubbogo.yaml
spring.dubbo.server.api.addr=127.0.0.1:20005
spring.dubbo.server.api.driver=api
spring.dubbo.server.api.protocol=dubbo
```

`conf/dubbogo.yaml`:

```yaml
dubbo:
  application:
    name: greeter-config-center
    module: examples/config-center
  config-center:
    protocol: zookeeper
    address: 127.0.0.1:2181
    data-id: dubbo.json
    file-extension: json
    group: dubbo
```

## Smoke Test

```bash
./check.sh
```

`check.sh` starts ZooKeeper, seeds the node, runs the example and requires both
`SMOKE OK` and the exported URL with `group=center-group`. The compose project
is torn down on exit. Skipped gracefully without docker.
