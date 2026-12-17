# starter-trpc

[English](README.md) | [中文](README_CN.md)

`starter-trpc` runs one tRPC server per process as a bean exported as a `gs.Server`. The tRPC side is configured the tRPC-Go way, in a `trpc_go.yaml` file, and the
starter translates none of it: listening, filters, client backends, plugins and the admin
server are all that file's, exactly as [tRPC-Go documents them][framework-conf]. The starter
starts the file the way `trpc.NewServer` does, and Go-Spring adds the lifecycle and the
container around it.

The starter registers no service: the application contributes a `StarterTRPC.Driver` bean, which
builds the server on the starter's standard assembly and registers its services on it — the same
calls it would make on what `trpc.NewServer` returns. Naming the bean in `spring.trpc.driver` is
what makes the process a server:

```go
import StarterTRPC "go-spring.org/starter-trpc"

type apiDriver struct{ repo *Repo }

func (d *apiDriver) CreateServer(ctx context.Context, name string, c StarterTRPC.Config) (*StarterTRPC.Server, error) {
	s, err := StarterTRPC.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	greet.RegisterGreetServiceService(s, &GreetServiceImpl{repo: d.repo})
	return s, nil
}

func init() {
	gs.Provide(func(repo *Repo) StarterTRPC.Driver { return &apiDriver{repo} }).Name("api")
}
```

```properties
spring.trpc.conf=trpc_go.yaml
spring.trpc.driver=api
```

```yaml
# trpc_go.yaml — the framework file, as upstream defines it
server:
  filter:
    - recovery
  service:
    - name: trpc.helloworld.greet.GreetService
      ip: 127.0.0.1
      port: 8000
  admin:
    ip: 127.0.0.1
    port: 11014
client:
  service:
    - callee: trpc.helloworld.greet.GreetService
      target: ip://127.0.0.1:8000
      timeout: 1000
```

With that file, the generated client stubs are called with no option — `pb.NewGreetServiceClientProxy()`
finds the target and timeout by callee name — and an ecosystem filter is two lines: import it,
name it in `filter`.

## Configuration

| Key | Default | Description |
| --- | --- | --- |
| `spring.trpc.conf` | `trpc_go.yaml` | Path of the framework file `trpc_go.yaml`. Everything else is configured there, in tRPC-Go's own keys |
| `spring.trpc.driver` | — | Name of the `Driver` bean that assembles the server. Setting it is what makes this process a server; empty means the single `Driver` bean in the container, an ambiguity error once the application contributes its own |

The server is created only when the application sets `spring.trpc.driver`; the starter alone
starts nothing.

## What the starter does with the file

`NewServer` runs the startup sequence of `trpc.NewServer`: load the file, publish it as the
global `Config`, set plugins up (`plugins:`), register the client backends (`client:`), size
`GOMAXPROCS` to the container, build the server with the named filters. Options override the
file, as they do upstream. The plugins are closed when the server closes.

It differs from `trpc.NewServer` in how it fails: a file that cannot be loaded, a plugin or a
filter named but never imported — each is returned as a construction error, where upstream
panics.

## Building the server

`Driver` is the only code seam — one per process, like the server:

```go
type Driver interface {
	CreateServer(ctx context.Context, name string, c Config) (*Server, error)
}
```

The starter registers the bundled `DefaultDriver` — `NewServer` on the configured file, no
service registered — unconditionally, and the application contributes its own `Driver` bean;
because the driver is a bean, it injects whatever the services need. An error it returns fails
the server's construction.

Server options that override the file (`WithMaxRoutines`, `WithTLS`, ...) have no key here: a
driver that needs some calls `NewServer(c, opts...)` itself, then registers its services on the
result. The native server is embedded, so registration is the same call as on what
`trpc.NewServer` returns.

## Examples

| Directory | What it shows |
| --- | --- |
| [`example-basic`](example-basic/) | the basics: the framework file, filters, a plugin, metadata, timeouts, the admin server, business error codes, asynchronous work |
| [`example-tls`](example-tls/) | TLS and mutual TLS: the service and client entries carry their certificate pairs and CAs |
| [`example-validation`](example-validation/) | request validation from `validate` annotations, enforced by the `validation` filter |
| [`example-retry`](example-retry/) | retry and hedging from the `slime` plugin: error-code retry, and a second attempt before the first answers |
| [`example-stream`](example-stream/) | server, client and bidirectional streaming, with stream filters on both sides |
| [`example-restful`](example-restful/) | one protobuf service served over the tRPC protocol, generic HTTP RPC and RESTful at once, plus a standard HTTP handler |
| [`example-tracing`](example-tracing/) | distributed tracing with the OpenTelemetry filter, exported to Jaeger over OTLP |
| [`example-observability`](example-observability/) | call metrics in the Prometheus format, a business counter, rpcz and the debuglog filter |
| [`example-naming-consul`](example-naming-consul/) | two instances registered in Consul, reached by name and load balanced; deregistration on stop |
| [`example-naming-polaris`](example-naming-polaris/) | Polaris as a naming service: weighted balancing and a circuit breaker, on a fork of the Polaris Go SDK |

Each is its own module with its own `trpc_go.yaml`, `check.sh` and README written as a lesson.

## Lifecycle

`Run` calls `Serve` in a goroutine after the readiness signal and parks until the server exits;
`Stop` closes the server with `server.Close(nil)`, which runs the shutdown hooks (the plugins'
`Close`), unblocks `Serve` and makes `Run` return.

## A process that only calls

A job, a one-off tool or a test that calls tRPC services and serves none still needs the
framework file loaded — plugins set up, client backends registered. It contributes a
`StarterTRPC.SetupFunc` instead of naming a driver, and the starter loads the file and calls it:

```go
ready := make(chan struct{})
gs.Provide(func() StarterTRPC.SetupFunc {
	return func() error {
		close(ready) // the naming plugins and client backends are ready now
		return nil
	}
})
```

The two never both apply: a process that sets `spring.trpc.driver` gets the file loaded by its
server, and no framework bean is created beside it.

## Limits worth knowing

- **One process, one file.** tRPC-Go holds a single global `Config` per process, and the starter
  follows it: there is one server per process. A process that serves several tRPC services lists
  them under the one file's `server.service`.
- **No hot restart.** `SIGUSR2` makes `Serve` fork a new process, which does not fit a
  Go-Spring container; leave that signal alone.
- **Two log systems.** tRPC-Go's own logger (which the ecosystem filters write through) and
  Go-Spring's are separate; the output of both appears on the console.

[framework-conf]: https://github.com/trpc-group/trpc-go/blob/main/docs/user_guide/framework_conf.md
