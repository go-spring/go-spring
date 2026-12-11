# starter-kitex Service Discovery Example (Consul)

One Kitex service runs as two instances. Both register under the same service name in Consul, and the
caller reaches the service by name: the resolver returns both instances and Kitex's load balancer
spreads the calls between them. Stop one instance and Kitex's `Stop` deregisters it, so the caller
reaches only the other.

[English](README.md) | [中文](README_CN.md)

## What it teaches

**1. How a provider registers.** Registration is a native server option the Driver passes:

```go
r, _ := consul.NewConsulRegister(consulAddr())
opts = append(opts, server.WithRegistry(r))

svr := server.NewServer(opts...)
echoservice.RegisterService(svr, &EchoServiceImpl{instance: name})
```

Kitex registers the service once `Run` starts serving and deregisters it inside `Stop`, so the
starter's lifecycle drives both. The registry registers the listening address it observes: with
`addr=:8891` that is the host's non-loopback IPv4, which is what Consul's TCP health check probes.

**2. How a caller discovers.** The client names the service, not an address:

```go
resolver, _ := consul.NewConsulResolver(consulAddr())
cli, _ := echoservice.NewClient(
    "echo-service",            // the name both instances registered under
    client.WithResolver(resolver),
)
```

`Resolve` asks Consul's health API for passing instances; Kitex caches the result and refreshes it
(default every 5s), so a deregistered instance leaves the caller's view shortly after `Stop`.

**3. Load balancing is the default.** With two instances returned, Kitex's load balancer distributes
calls between them. The response carries the config entry name (`a` or `b`), so the smoke test can
prove both were hit rather than trust the balancer's statistics.

**4. Deregistration is `Stop`'s job.** The example stops instance `b` through Kitex's native `Stop`,
then reads the resolver again: it lists one instance, and five subsequent calls are all answered by
`a`. The client still caches endpoints for a few seconds, so a stopped instance may briefly cause a
failed call; the assertion tolerates that and fails only if `b` answers or no call succeeds.

**5. The registered address must be reachable by Consul.** Consul health-checks every instance over
TCP and drops it from discovery when the check goes critical. The example runs on the host and
publishes the host's LAN IPv4, which the Compose-managed Consul container can reach. Registering
`127.0.0.1` with a containerized Consul would make Consul probe itself.

## Configuration

`conf/app.properties` holds two entries under one service name:

```properties
spring.kitex.a.driver=kitexRegistryDriver
spring.kitex.a.addr=:8891
spring.kitex.a.name=echo-service
spring.kitex.b.driver=kitexRegistryDriver
spring.kitex.b.addr=:8892
spring.kitex.b.name=echo-service
```

The entry names `a`/`b` identify the instances and travel in the responses; `name` is the service name
both register under and the caller resolves. `CONSUL_ADDR` (default `127.0.0.1:8500`) points at the
Consul HTTP API.

## Manual Testing

Start Consul, then the example in manual mode:

```bash
docker-compose -f docker-compose.yml up -d consul
CONSUL_ADDR=127.0.0.1:8500 go run . -manual
```

Both instances register under `echo-service`; `curl http://127.0.0.1:8500/v1/health/service/echo-service?passing`
shows them. Press `Ctrl+C` to stop.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts Consul, runs the example, and asserts both instances answer, then that stopping `b`
deregisters it and only `a` answers. Needs docker; skipped gracefully without it. Exit code 0 means
pass.

## Limits worth knowing

- **One process hosts both instances.** Kitex has no one-file-per-process config; `${spring.kitex.<name>}`
  entries run side by side, so the example demonstrates two independently registered servers in one
  binary.
- **The registry needs a reachable address.** `NewConsulRegister` installs a TCP health check on the
  listening address. A loopback address works only when Consul shares the host's network namespace.
- **The caller's view is cached.** Kitex refreshes a cached resolution about every 5s; a call in that
  window may still target a just-stopped instance.
