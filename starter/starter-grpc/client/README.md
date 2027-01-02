# starter-grpc/client

[English](README.md) | [中文](README_CN.md)

The outbound (client) half of `starter-grpc`: a §2.2 config-driven client
starter. Each `spring.grpc-client.<name>` entry becomes one `*Client` bean named
`<name>`; `Client` embeds `*grpc.ClientConn`, so generated stubs take it
directly.

## Configuration

```properties
# Discovery routing: service-name resolves through a discovery backend and is
# balanced by this module's resolver + picker.
spring.grpc-client.echo.service-name=echo
spring.grpc-client.echo.discovery=default

# Or a fixed address (also the mesh-mode arm):
# spring.grpc-client.echo.addr=127.0.0.1:9090
```

```go
import StarterGRPCClient "go-spring.org/starter-grpc/client"

type Service struct {
    Conn *StarterGRPCClient.Client `autowire:"echo"`
}
```

- **Addressing** — `service-name` + `discovery` routes through in-process
  discovery and load balancing (`gsdiscovery://<discovery>/<service-name>`);
  `addr` dials a fixed address directly. One of the two is required;
  service-name wins, and mesh mode dials `addr` (see `discovery.Addressing`).
- **Selection chain and governance** — a discovery-routed entry registers its
  load-balancing chain with `loadbalance.Manager` at construction under the
  label `grpc:<service-name>` (a fixed-address entry is governed under
  `grpc:<addr>`), and releases it on `Close`; a second entry on the same service
  label fails at construction.
- **Governance and observability** — every unary RPC runs through the entry's
  executor (declared as `rpc.client`, `rpc.system=grpc`,
  `rpc.method=<full method>`), so timeout/retry, breaker and rate-limit rules
  hot-reload; `Unavailable` is retryable. Streaming RPCs do not pass through
  this interceptor.
- **TLS** — the shared `tls` block (`tls.enabled`, `tls.ca-file`,
  `tls.cert-file` / `tls.key-file`, `tls.server-name`); disabled means gRPC's
  plaintext insecure credentials.
- **Driver** — each entry selects a `Driver` bean through the `driver` key
  (defaulting to `spring.grpc-client.default-driver`); the bundled
  `DefaultDriver` is registered unconditionally.
- **Lazy connect** — like `grpc.NewClient`, construction does not connect; gRPC
  connects on the first RPC or `Connect`. `Close` is the bean destroy hook,
  closing the connection and releasing the chain and executor.

Examples: [`examples/basic`](examples/basic), [`examples/discovery`](examples/discovery),
[`examples/governance`](examples/governance).
