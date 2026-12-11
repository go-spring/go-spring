# starter-trpc

[English](README.md) | [中文](README_CN.md)

`starter-trpc` runs one tRPC server per process as a bean exported as a `gs.Server`. The tRPC side is configured the tRPC-Go way, in a `trpc_go.yaml` file, and the
starter translates none of it: listening, filters, client backends, plugins and the admin
server are all that file's, exactly as [tRPC-Go documents them][framework-conf]. The starter
starts the file the way `trpc.NewServer` does, and Go-Spring adds the lifecycle and the
container around it.

The starter registers no service: the application contributes a `StarterTRPC.RegisterFunc` function,
and the server calls it with itself once the file is loaded. The registration inside is the same
call it would make on what `trpc.NewServer` returns:

```go
import StarterTRPC "go-spring.org/starter-trpc"

func init() {
	gs.Provide(func(repo *Repo) StarterTRPC.RegisterFunc {
		return func(s *StarterTRPC.Server) error {
			greet.RegisterGreetServiceService(s, &GreetServiceImpl{repo: repo})
			return nil
		}
	})
}
```

```properties
spring.trpc.conf=trpc_go.yaml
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

The server is created only when the application contributes a `RegisterFunc`; the starter
alone starts nothing.

## What the starter does with the file

`NewServer` runs the startup sequence of `trpc.NewServer`: load the file, publish it as the
global `Config`, set plugins up (`plugins:`), register the client backends (`client:`), size
`GOMAXPROCS` to the container, build the server with the named filters, then call the `RegisterFunc`
on it. Options override the file, as they do upstream. The plugins are closed when the
server closes.

It differs from `trpc.NewServer` in how it fails: a file that cannot be loaded, a plugin or a
filter named but never imported — each is returned as a construction error, where upstream
panics.

## Registering services

`RegisterFunc` is one function per process, like the server. It is normally built by a constructor, whose
parameters are injected; a plain function value works too and gets nothing injected. An error it
returns fails the server's construction.

Server options that override the file (`WithMaxRoutines`, `WithTLS`, ...) have no key here: they
are what `NewServer(c, r, opts...)` takes.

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
`StarterTRPC.SetupFunc` instead of a `RegisterFunc`, and the starter loads the file and calls it:

```go
ready := make(chan struct{})
gs.Provide(func() StarterTRPC.SetupFunc {
	return func() error {
		close(ready) // the naming plugins and client backends are ready now
		return nil
	}
})
```

The two never both apply: a process with a `RegisterFunc` gets the file loaded by its server.

## Limits worth knowing

- **One process, one file.** tRPC-Go holds a single global `Config` per process, and the starter
  follows it: there is one server per process. A process that serves several tRPC services lists
  them under the one file's `server.service`.
- **No hot restart.** `SIGUSR2` makes `Serve` fork a new process, which does not fit a
  Go-Spring container; leave that signal alone.
- **Two log systems.** tRPC-Go's own logger (which the ecosystem filters write through) and
  Go-Spring's are separate; the output of both appears on the console.

[framework-conf]: https://github.com/trpc-group/trpc-go/blob/main/docs/user_guide/framework_conf.md
