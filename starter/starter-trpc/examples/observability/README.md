# starter-trpc Observability Example

One tRPC call observed three ways, all of it through `trpc_go.yaml` and anonymously imported
plugins: call metrics in the Prometheus format, a business counter of the application's own, and
rpcz — recent calls readable through the admin server. A filter logs every request as well.

[English](README.md) | [中文](README_CN.md)

## What it teaches

**1. Observability is plugins plus filters.** Each capability is a plugin package, imported for its
side effects and named in the yaml:

| Capability | Import | Enabled by |
| --- | --- | --- |
| Call metrics | `trpc-metrics-prometheus` | `plugins.metrics.prometheus` + the `prometheus` filter |
| Business metrics | trpc-go's own `metrics` package | `metrics.IncrCounter` in code, into the same sink |
| Call records | built in | `server.admin.rpcz`, read through the admin's `/cmds/rpcz/spans` |
| Request logs | `trpc-filter/debuglog` | `plugins.tracing.debuglog` + the `debuglog` filter |
| Log output | built in | `plugins.log.default`: writer, rolling file, JSON formatter |
| Runtime metrics | `trpc-metrics-runtime` | imported anonymously + `plugins.runtime.stat` |

**2. The Prometheus plugin serves its own HTTP port.** It does not hang off the admin server: it
listens on the configured `ip:port` at `/metrics`. Names are `<namespace>_<subsystem>_<metric>`,
as in `Development_trpc_ServerFilter_requests`.

**3. The `prometheus` filter instruments every call** on the server side and the client side, by
service, method and code:

```
Development_trpc_ServerFilter_requests{CallerMethod="",CalleeMethod="/trpc.helloworld.observe.Greeter/SayHi",Code="0",...}
```

A business error code — 12001 here — becomes a label value, so an error rate is one query away.

**4. Business metrics go through the standard API**, `metrics.IncrCounter` and its siblings. The
upstream docs ask services to use only these, so the framework can forward them to a monitoring
platform; the code never names the backend and survives a change of metrics plugin.

**5. rpcz is the in-process call record.** `server.admin.rpcz` with `fraction: 1` records every
call in memory, read through `/cmds/rpcz/spans?num=N` on the admin server. It is not distributed
tracing — it is what you read to debug one process, with no backend.

**6. Logs are a plugin too.** `plugins.log.default` is a list of outputs: here one rolling file,
JSON formatted, written synchronously. The debuglog filter's request lines land in
`logs/observability.log`, which the self-test reads back.

**7. Runtime metrics are one import.** `trpc.group/trpc-go/trpc-metrics-runtime` reports
goroutines, threads, GOMAXPROCS, GC pauses and memory into the same metrics sink once a minute;
`plugins.runtime.stat` is the switch. It is too slow for the smoke test, so the example wires it
but does not assert it.

**8. debuglog has four shapes**: `debuglog` (full), `simpledebuglog` (no bodies), `pjsondebuglog`
and `jsondebuglog`. Name the one you want in the filter list, or tune it under the plugin config.

## On tracing

The last release of tRPC's OpenTelemetry plugin (`trpc-opentelemetry`) is written against the
OpenTelemetry SDK v1.16 API, which differs from this repository's v1.45 in one interface
(`metric.Exporter`), so it does not compile as is. The gap is six lines; `example-tracing` uses
the plugin through a fork carrying the fix, and that is where tracing is shown. This example
covers metrics, call records and logs.

## Layout

- `idl/greet.proto`: the service
- `main.go`: the implementation, with one business counter, and the self-test
- `trpc_go.yaml`: the filters, the plugins and rpcz on the admin server

## Manual Testing

```bash
cd starter/starter-trpc/examples/observability
go run . -manual
```

In another terminal:

```bash
curl 127.0.0.1:8113/metrics | grep -i greet            # metrics
curl '127.0.0.1:11015/cmds/rpcz/spans?num=5'            # recent calls
curl 127.0.0.1:11015/cmds/loglevel?logger=default -XPUT -d value="debug"   # more logs
```

Press Ctrl+C to stop the service after verification.

## Smoke Test

```bash
./check.sh
```

The self-test asserts that the metrics hold both codes and the business counter, and that rpcz
holds the calls. No external service is needed; exit code 0 means pass.
