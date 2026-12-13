# Nacos discovery example (starter-dubbo)

[English](README.md) | [中文](README_CN.md)

Service registration & discovery through **Nacos**, using a
[dubbo-go](https://dubbo.apache.org/en/overview/mannual/golang-sdk/)
`GreetService` over the **Triple** protocol (protobuf-over-HTTP/2, gRPC
wire-compatible). On startup the provider registers `greet.GreetService` into
Nacos; the consumer resolves a live provider address from that same Nacos
instead of dialing a hard-coded `host:port`.

Nacos is both a discovery center **and** a config center; after running the example you
can browse the registered instance in its built-in console at
<http://127.0.0.1:8848/nacos> (default login `nacos`/`nacos`).

This example lives under [`starter-dubbo`](../../README.md) next to the other
runnable examples. The discovery examples (etcd / nacos / polaris / zookeeper)
share the same application shape; only the registry in `provider/conf/dubbogo.yaml`
and `consumer/main.go` and the application name in `conf/app.properties` differ.

## Verification

Same round-trip as the etcd example, through Nacos. Before starting either
process the script probes the Nacos gRPC channel (9848) directly, because HTTP
readiness appears earlier and dubbo-go does not retry the config read.

## Layout

```
examples/discovery-nacos/
├── idl/greet.proto          # protobuf IDL
├── idl/greet.pb.go          # protoc-generated messages (DO NOT EDIT)
├── idl/greet.triple.go      # Triple-generated stubs (DO NOT EDIT)
├── idl/gen-code.sh          # regenerates idl/*.go from the IDL
├── provider/handler.go      # GreetProvider + RegisterFunc (service registration; registry comes from conf/dubbogo.yaml)
├── provider/main.go         # gs.Run(); long-lived, registers into Nacos
├── provider/conf/app.properties  # provider config (listen address + native config file)
├── provider/conf/dubbogo.yaml    # application name + Nacos registry
├── consumer/main.go         # gs-wired consumer: starter's client + one reference bean; asserts and exits
├── consumer/conf/app.properties  # consumer config (HTTP server off + native config file)
├── consumer/conf/dubbogo.yaml    # application name + Nacos registry
├── docker-compose.yml       # local Nacos (standalone)
└── scripts/smoke-test.sh    # smoke test: up nacos+provider, run consumer, tear down
```

## The discovery configuration

The registry is a dubbo-go native block, the same shape on both sides: each
process points `spring.dubbo.global.config-file` at its own `dubbogo.yaml`.

```yaml
dubbo:
  registries:
    nacos:
      protocol: nacos
      address: 127.0.0.1:8848
```

The consumer no longer builds a client by hand. The starter creates one
`*client.Client` on the shared instance, and `consumer/main.go` only turns it
into the reference bean:

```go
gs.Provide(greet.NewGreetService)   // *client.Client is autowired; Dial runs once
```

The consumer resolves `greet.GreetService` — the interface name baked into the
Triple stub — from the same discovery center.

## Run

```bash
docker compose up -d          # or docker-compose up -d
go run ./provider &           # long-lived, registers into Nacos
go run ./consumer             # discovers via Nacos and calls
```

Expected consumer output:

```
Response from discovered provider: Hello, Dubbo-Go!
```

Or the one-shot smoke test:

```bash
bash scripts/smoke-test.sh
```

## Verification status (known blocker)

As of 2026-12-13 the current smoke-test changes are **not verified end to end**.

The failure was reproduced and its cause identified: Nacos 2.x answers its HTTP
readiness endpoint before its gRPC channel (8848+1000) can serve, while both the
provider's `interface -> application` mapping publish and the consumer's
discovery read go through that channel. The SDK gives up after a few start-up
attempts a few milliseconds apart, and dubbo-go does not retry, so the mapping
is missing and the consumer reports `No provider available`. The current changes
add a canary (`scripts/wait-nacos`) that waits for a real gRPC read/write and a
retry in the consumer. They build and vet cleanly, but the full smoke run has
not passed.

The blocker is environmental, not the example: `nacos/nacos-server:v2.3.2` is
amd64-only and hangs on cold start under arm64 emulation on the machine used
here; a `docker restart` makes it ready in about 45 seconds. Verify on amd64 (or
after the container is confirmed fully ready) before relying on the smoke
result. Do not treat this example as verified until then.
