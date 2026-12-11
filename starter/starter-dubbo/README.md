# starter-dubbo

[English](README.md) | [中文](README_CN.md)

`starter-dubbo` turns each `${spring.dubbo.<name>}` entry into one dubbo server bean exported as a
`gs.Server`. The starter registers no service and installs no interceptor or middleware: a
`Driver` owns the whole assembly. The bundled `DefaultDriver` is the standard assembly — a
dubbo-go instance named by `name` with one protocol bound to `addr`, and its server, no registry.
The application provides its own `Driver` bean when it wants to register services or add native
options.

```go
import StarterDubbo "go-spring.org/starter-dubbo"

type apiDriver struct {
	StarterDubbo.DefaultDriver
}

func (d apiDriver) CreateServer(ctx context.Context, name string, c StarterDubbo.Config) (*StarterDubbo.Server, error) {
	svr, err := d.DefaultDriver.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	if err := greet.RegisterGreetServiceHandler(svr.Dubbo(), &GreetProvider{}); err != nil {
		return nil, err
	}
	return svr, nil
}

func init() {
	gs.Provide(func() StarterDubbo.Driver { return apiDriver{} }).Name("dubboApiDriver")
}
```

```properties
spring.dubbo.api.addr=127.0.0.1:20000
spring.dubbo.api.driver=dubboApiDriver
```

## Configuration

| Key | Default | Description |
| --- | --- | --- |
| `spring.dubbo.<name>.driver` | — | Name of the `Driver` bean assembling this instance. Empty means the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use |
| `spring.dubbo.<name>.addr` | — (required) | Listen address `host:port`; the instance does not exist without it |
| `spring.dubbo.<name>.name` | `go-spring` | dubbo application name |
| `spring.dubbo.<name>.protocol` | `tri` | dubbo protocol: `tri`, `dubbo`, `jsonrpc` or `rest` |

## Customizing the Driver

- **Add**: embed `DefaultDriver` (or call `DefaultDriver.CreateServer`), then register services on
  `Server.Dubbo()`.
- **Replace**: call `Config.InstanceOptions`, append the application's registry, metrics, tracing
  and shutdown options, build the instance and its server, and return it through
  `StarterDubbo.NewServer(cfg, server)`.

```go
func (d apiDriver) CreateServer(_ context.Context, _ string, c StarterDubbo.Config) (*StarterDubbo.Server, error) {
	opts, err := c.InstanceOptions()
	if err != nil {
		return nil, err
	}
	opts = append(opts, dubbo.WithMetrics(metrics.WithPrometheus())) // any dubbo.InstanceOption
	ins, err := dubbo.NewInstance(opts...)
	if err != nil {
		return nil, err
	}
	svr, err := ins.NewServer()
	if err != nil {
		return nil, err
	}
	return StarterDubbo.NewServer(c, svr), nil
}
```

## Examples

| Directory | What it shows |
| --- | --- |
| [`example-basic`](example-basic/) | one served instance without a registry: a Driver bean with an injected bean that registers a Triple service; both ADD and REPLACE driver shapes; business error, consumer timeout and Triple metadata |
| [`example-stream`](example-stream/) | Triple streaming in all three modes: server streaming `Count`, client streaming `Sum` and bidirectional `Talk`; the generated `MethodInfo` table dispatches each stream, and the example asserts order, sum, echo and normal close |
| [`example-tls`](example-tls/) | Triple over mutual TLS: the REPLACE driver appends `dubbo.WithTLS`, the certificates are generated at startup, and a client without a certificate is rejected |
| [`example-retry`](example-retry/) | the default failover cluster and `client.WithClientRetries`: the same handler succeeds on the third attempt with retries=2 and fails on the first with retries=0 |
| [`example-naming-zookeeper`](example-naming-zookeeper/) | service discovery through ZooKeeper: the REPLACE driver appends `dubbo.WithRegistry`, the consumer resolves the interface and group with no address configured, and `check.sh` starts the registry in docker |
| [`example-observability`](example-observability/) | RPC metrics and spans: the REPLACE driver appends `dubbo.WithMetrics` (Prometheus endpoint) and `dubbo.WithTracing` (stdout exporter); the example asserts the provider and consumer counters over HTTP and `check.sh` asserts the flushed span name |

## Lifecycle

A bad address fails at construction. `Run` serves after the readiness signal. dubbo-go's
`*server.Server` has no `Stop`: `Serve` blocks on an unbounded select and dubbo-go's graceful
shutdown is driven by its own OS signal handler (installed by `NewServer`). `Stop` therefore only
makes `Run` return and lets Go-Spring finish; the listener is released when the process exits.

## Limits worth knowing

- **One served server per process.** dubbo-go keys exported services in process-global maps, and
  its internal health and reflection services are exported by every server without a per-instance
  key. Configuring two `${spring.dubbo.*}` entries that both serve fails at startup with
  `service already defined`. The starter creates one bean per entry, but a process serves one.
- **Graceful shutdown is dubbo-go's.** `NewServer` installs dubbo-go's signal handler, which calls
  `os.Exit` after its own drain steps. `graceful_shutdown.Init` is a process-wide `sync.Once`, so
  the first server's shutdown options win; disable the internal handler with
  `dubbo.WithShutdown(graceful_shutdown.WithoutInternalSignal())` in a REPLACE driver when
  Go-Spring should own the signal.
- **Per-call timeout is overwritten.** `client.WithCallRequestTimeout` sets an invocation
  attachment, which Triple's `parseAttachments` replaces with the URL timeout; configure the
  timeout at the consumer level (`client.WithClientRequestTimeout`) instead.
- **The rest belongs to the application.** Registries, config centers, metadata report, metrics,
  tracing, filters, the dubbo-go logger and governance (rate limiting, fault injection) are not
  built in; pass them as `dubbo.InstanceOption` in your Driver.
- **Two names.** `spring.dubbo.<name>.name` is the dubbo application name; the `${name}` in the key
  is the Go-Spring instance name (the bean is `dubbo.<name>`). A process runs one instance, so the
  two usually agree.
