# starter-dubbo Naming Example (ZooKeeper)

One Triple provider registers itself in ZooKeeper; the caller resolves `greet.GreetService` by
interface and group through the registry, without ever naming the server's address.

[English](README.md) | [中文](README_CN.md)

## Verification

The provider registers into ZooKeeper from the native file; the consumer
resolves interface + group back through the same registry. `check.sh` starts
ZooKeeper and asserts the discovered call, and the exported URL shows the group
supplied by the server entry.

## What it teaches

**1. The registry comes from dubbo-go's own config file, not a starter key.**
`spring.dubbo.global.config-file` points at `conf/dubbogo.yaml`, whose `dubbo:` block is handed to
the instance verbatim:

```yaml
dubbo:
  application:
    name: greeter-naming
  registries:
    zk:
      protocol: zookeeper
      address: 127.0.0.1:2181
  consumer:
    request-timeout: 2s
    retries: 1
```

The starter's only other configuration is the server entry; the service is registered by a
`Driver`:

```go
func(name string, s *server.Server) error {
    return greet.RegisterGreetServiceHandler(s, &GreetProvider{instance: name},
        server.WithGroup("naming"))
}
```

When the server starts serving, dubbo-go publishes the application instance into
`/services/<application-name>/<ip:port>` and the interface metadata is served by the instance's
metadata service. No starter code is involved.

**2. The consumer is built on the same injected instance.** The example's `Driver` bean takes
the process-level `*dubbo.Instance` as a constructor parameter and captures it; the client is then
created from it, so the file's `registries` and `consumer:` defaults apply with no second instance
and no hard-coded registry:

```go
// The starter's *client.Client is injected; the reference names the group.
svc, _ := greet.NewGreetService(cli, client.WithGroup("naming"))
```

`consumer.check: false` in `conf/dubbogo.yaml` lets the reference be dialed before the provider's
registration has propagated; the example's call loop waits for the provider instead. The value of
`client.WithGroup` must match `server.WithGroup` above.

**3. Discovery is observable in the registry.** The script starts ZooKeeper first; the example then
prints the transition. On a passing run the log shows the subscription starting with zero
instances, an instance notification with one instance, the metadata fetch from the provider's
metadata service, and finally the resolved endpoint `tri://127.0.0.1:20003/greet.GreetService`.

**4. The endpoint the provider registers must be reachable by the consumer.** Here both roles run
on the host and only ZooKeeper runs in docker, so the registered `127.0.0.1:20003` is exactly what
the consumer dials. ZooKeeper does not probe providers, so there is no container-to-host health
check to satisfy (unlike Consul/Nacos).

## Limit: one served server, one application per process

dubbo-go serves at most one server per process, and its application-level metadata registry is
keyed by registry id. This example therefore serves one provider and runs the consumer in the same
process, under the same application name (`greeter-naming`). That name is what ZooKeeper lists the
instance under, and what the reference's interface-to-application mapping resolves to.

To demonstrate load balancing, run each provider in its own process (or module) with a distinct
port and the same application name and group; the consumer code above stays unchanged and
dubbo-go's random load balancer spreads calls over the healthy instances. Do not add a second
served server on the same protocol kind to this process: it fails at startup with `service
already defined`.

## Layout

- `main.go`: the `Driver` that registers the provider, and the self-asserting consumer
- `conf/app.properties`: the one server entry
- `conf/dubbogo.yaml`: the native dubbo-go config (application name and ZooKeeper registry)
- `docker-compose.yml`: ZooKeeper only, with an `ruok` health check
- `check.sh`: starts ZooKeeper through `scripts/smoke/lib.sh`, runs the example, requires `SMOKE OK`

## Configuration

`conf/app.properties`:

```properties
spring.http.server.enabled=false

spring.dubbo.server.naming.addr=127.0.0.1:20003
spring.dubbo.server.naming.driver=api
spring.dubbo.server.naming.protocol=tri
spring.dubbo.global.config-file=conf/dubbogo.yaml
```

The ZooKeeper address is a dubbo-go option in `main.go`, not a starter key.

## Manual Testing

Terminal 1, start the registry:
```bash
docker-compose -f docker-compose.yml up -d zookeeper
```

Terminal 2, run the self-asserting example (it starts the provider, discovers it, calls it, and
exits):
```bash
go run .
```

To keep the provider up and call it from another process, run `go run . -manual` and use the
consumer snippet from "What it teaches" in a separate program.

## Smoke Test

```bash
GOWORK=off ./check.sh
```

`check.sh` requires docker, starts ZooKeeper, waits for its health check, runs the example, and
requires the `SMOKE OK` marker. The compose project is torn down on exit. Exit code 0 means pass;
without docker the script skips gracefully.
