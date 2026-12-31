# starter-kitex Service Discovery Example (Consul)

One Kitex server registers under one service name in Consul, and the caller
reaches it by name: the resolver returns the instance and the client calls it
without a hard-coded address. Stopping the native server through Kitex's `Stop`
deregisters it, so the resolver lists nothing and calls stop succeeding.

[English](README.md) | [中文](README_CN.md)

## What it teaches

**1. How the provider registers.** Registration is a native server option the
`Server` bean passes to `NewInstance`:

```go
gs.Provide(func() StarterKitex.Server { return apiServer{} }).Name("kitex")

func (apiServer) Build(ctx context.Context, name string, config StarterKitex.Config, runtime *inbound.Runtime) (*StarterKitex.Instance, error) {
	r, err := consul.NewConsulRegister(consulAddr())
	if err != nil {
		return nil, err
	}
	instance, err := StarterKitex.NewInstance(config, server.WithRegistry(r)) // the registry rides the native server from construction
	if err != nil {
		return nil, err
	}
	return instance, echoservice.RegisterService(instance.Server, &EchoServiceImpl{})
}
```

Kitex registers the service once `Run` starts serving and deregisters it inside
`Stop`, so the starter's lifecycle drives both. The registry registers the
listening address it observes: with `addr=:8888` that is the host's
non-loopback IPv4, which is what Consul's TCP health check probes.

**2. How a caller discovers.** The client names the service, not an address:

```go
resolver, _ := consul.NewConsulResolver(consulAddr())
cli, _ := echoservice.NewClient(
    "echo-service",            // the name the server registered under
    client.WithResolver(resolver),
)
```

`Resolve` asks Consul's health API for passing instances; Kitex caches the
result and refreshes it (default every 5s), so a deregistered instance leaves
the caller's view shortly after `Stop`.

**3. Deregistration is `Stop`'s job.** The example keeps the native server the
`Server` bean built and calls its `Stop`. It then reads the resolver
again: Consul reports no service, and calls the client makes stop succeeding.
The client still caches endpoints for a few seconds, so the assertion polls
until the first failure rather than expecting it immediately.

**4. The registered address must be reachable by Consul.** Consul
health-checks every instance over TCP and drops it from discovery when the
check goes critical. The example runs on the host and publishes the host's LAN
IPv4, which the Compose-managed Consul container can reach. Registering
`127.0.0.1` with a containerized Consul would make Consul probe itself.

## Configuration

`conf/app.properties`:

```properties
spring.kitex.addr=:8888
spring.kitex.name=echo-service
spring.kitex.compatible-unary-middleware=true
```

`name` is both the advertised service name and the name the caller resolves.
`CONSUL_ADDR` (default `127.0.0.1:8500`) points at the Consul HTTP API.

## Manual Testing

Start Consul, then the example in manual mode:

```bash
docker-compose -f docker-compose.yml up -d consul
CONSUL_ADDR=127.0.0.1:8500 go run . -manual
```

The server registers under `echo-service`; `curl
http://127.0.0.1:8500/v1/health/service/echo-service?passing` shows it. Press
`Ctrl+C` to stop.

## Smoke Test

```bash
./check.sh
```

`check.sh` starts Consul, runs the example, and asserts the service answers by
name, then that stopping the native server deregisters it and calls no longer
succeed. Needs docker; skipped gracefully without it. Exit code 0 means pass.

## Limits worth knowing

- **One process holds one server.** Kitex's model is a single server per
  process, so this example proves registration, resolution by name and
  deregistration only. Multi-instance load balancing needs several processes
  registering under the same service name; it cannot be shown from one
  `spring.kitex` block.
- **The registry needs a reachable address.** `NewConsulRegister` installs a
  TCP health check on the listening address. A loopback address works only when
  Consul shares the host's network namespace.
- **The caller's view is cached.** Kitex refreshes a cached resolution about
  every 5s; a call in that window may still reach a just-stopped instance.
- **One protobuf provider, two transports.** When the service is defined in
  protobuf instead of Thrift, the same Kitex server speaks both KitexProtobuf
  (Kitex's own payload over TTHeader, the default) and gRPC (protobuf over
  HTTP/2) on one port: the server sniffs each connection and the caller picks
  the wire protocol per call with `client.WithTransportProtocol`. Provider code
  is the same — the Server bean still calls `NewInstance(config)` and
  `RegisterService`.
