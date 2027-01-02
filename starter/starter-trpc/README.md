# starter-trpc

[English](README.md) | [中文](README_CN.md)

Runs one tRPC server per process as a bean exported as a `gs.Server`. The tRPC side is configured the
tRPC-Go way, in a `trpc_go.yaml` file, and the starter translates none of it: listening, filters, client
backends, plugins and the admin server are all that file's, exactly as [tRPC-Go documents them][framework-conf].
The starter starts the file the way `trpc.NewServer` does, and Go-Spring adds the lifecycle and the container
around it. Design notes live in the package docs (`go doc go-spring.org/starter-trpc`).

## Quick start

```go
type apiServer struct{ repo *Repo }

func (s *apiServer) Build(ctx context.Context, name string, config StarterTRPC.Config, runtime *inbound.Runtime) (*StarterTRPC.Instance, error) {
	instance, err := StarterTRPC.NewInstance()
	if err != nil {
		return nil, err
	}
	greet.RegisterGreetServiceService(instance, &GreetServiceImpl{repo: s.repo})
	return instance, nil
}

func init() {
	gs.Provide(func(repo *Repo) StarterTRPC.Server { return &apiServer{repo} }).Name("trpc")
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
| `spring.trpc.conf` | `trpc_go.yaml` | Path of the framework file `trpc_go.yaml`. Everything else is configured there, in tRPC-Go's own keys; TLS included — the service and client entries' `tls_cert`, `tls_key`, `ca_cert` and `tls_server_name`, so there is no `spring.trpc.*.tls` key It cannot be empty; an empty value is rejected at bind time. |

The server bean is named `trpc`. It exists only when the application provides a `Server` bean with
that name; the starter alone starts nothing.

## Building the server

`Server` is the only code seam — one per process, like the server:

```go
type Server interface {
	Build(ctx context.Context, name string, config Config, runtime *inbound.Runtime) (*Instance, error)
}
```

It is called once with the family name and `Config`, and returns the server ready to serve; the
starter wraps it as the `ServerStarter` bean `trpc`, which owns the lifecycle. An error it returns
fails the server's construction. Because `Server` is a bean type, it injects whatever the services
need.

Two customization shapes:

- **ADD to the default.** Call `NewInstance`, then register services on the embedded
  `*server.Server` of `Instance`. This is the quick-start shape.
- **REPLACE.** Server options that override the file (`WithMaxRoutines`, `WithTLS`, ...) have no
  configuration key: a `Server` bean that needs some calls `NewInstance(opts...)`, then registers
  its services on the result.

Never branch on `name` inside a `Server` bean — `scripts/check-driver-name.sh` rejects it.

## Examples

| Directory | What it shows |
| --- | --- |
| [`examples/basic/`](examples/basic/) | the basics: the framework file, filters, a plugin, metadata, timeouts, the admin server, business error codes, asynchronous work |
| [`examples/tls/`](examples/tls/) | TLS and mutual TLS, configured in `trpc_go.yaml`: the service and client entries carry their certificate pairs and CAs |
| [`examples/validation/`](examples/validation/) | request validation from `validate` annotations, enforced by the `validation` filter |
| [`examples/retry/`](examples/retry/) | retry and hedging from the `slime` plugin: error-code retry, and a second attempt before the first answers |
| [`examples/stream/`](examples/stream/) | server, client and bidirectional streaming, with stream filters on both sides |
| [`examples/restful/`](examples/restful/) | one protobuf service served over the tRPC protocol, generic HTTP RPC and RESTful at once, plus a standard HTTP handler |
| [`examples/tracing/`](examples/tracing/) | distributed tracing with the OpenTelemetry filter, exported over OTLP to a receiver the example starts in-process |
| [`examples/observability/`](examples/observability/) | call metrics in the Prometheus format, a business counter, rpcz and the debuglog filter |
| [`examples/naming-consul/`](examples/naming-consul/) | two instances registered in Consul, reached by name and load balanced; deregistration on stop |
| [`examples/naming-polaris/provider/trpc_go.yaml`](examples/naming-polaris/provider/trpc_go.yaml) | Polaris as a naming service: weighted balancing and a circuit breaker, on a fork of the Polaris Go SDK |

Each is its own module with its own `trpc_go.yaml`, `check.sh` and README written as a lesson.

## Lifecycle

The module loads the file as soon as `spring.trpc` is configured: a file that cannot be loaded,
or a plugin named but never imported, fails there, before any bean is built. A filter named but
never imported, or an error from the `Server`, fails at construction. `Run` calls `Serve` in a
goroutine after the readiness signal and parks until the server exits; `Stop` closes the server
with `server.Close(nil)`, unblocks `Serve` and makes `Run` return. The plugins are closed by the
stopper the module registered, after the servers have stopped.

## A process that only calls

A job, a one-off tool or a test that calls tRPC services and serves none still needs the
framework file loaded — plugins set up, client backends registered. It needs nothing beyond
`spring.trpc.conf`: the module loads the file for every process that configures it, before any
bean is built, so a proxy created in a `Runner`, a handler or the smoke callback finds its
plugins and backends. Providing a `Server` bean is what makes a process a server; providing
none leaves it a caller.

## Limits worth knowing

- **One process, one file.** tRPC-Go holds a single global `Config` per process, and the starter
  follows it: there is one server per process. A process that serves several tRPC services lists
  them under the one file's `server.service`.
- **Two signal paths, and they cannot be turned off.** tRPC-Go's `Serve` installs
  SIGINT/SIGTERM/SIGSEGV/SIGUSR2 handlers every time and never removes them: SIGTERM reaches
  both Go-Spring and tRPC-Go, and tRPC-Go starts draining at once (possibly before Go-Spring's
  PreStop); `SIGUSR2` makes `Serve` fork a new process (graceful restart), which does not fit a
  Go-Spring container; `SIGSEGV` is in its shutdown signal table too. Do not send `SIGUSR2`.
- **The listener cannot be bound early.** Upstream `server.WithListener` is only accepted at
  construction and applies to every service (admin included), so the starter cannot bind before
  the readiness signal; a port conflict surfaces as a `Run` error after readiness.
- **Two log systems.** tRPC-Go's own logger (which the ecosystem filters write through) and
  Go-Spring's are separate; the output of both appears on the console.

[framework-conf]: https://github.com/trpc-group/trpc-go/blob/main/docs/user_guide/framework_conf.md
