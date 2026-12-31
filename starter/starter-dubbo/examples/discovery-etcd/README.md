# etcd discovery example (starter-dubbo)

[English](README.md) | [中文](README_CN.md)

Service registration & discovery through **etcd**, using a
[dubbo-go](https://dubbo.apache.org/en/overview/mannual/golang-sdk/)
`GreetService` over the **Triple** protocol (protobuf-over-HTTP/2, gRPC
wire-compatible). On startup the provider registers `greet.GreetService` into
etcd; the consumer resolves a live provider address from that same etcd instead
of dialing a hard-coded `host:port`.

This example lives under [`starter-dubbo`](../../README.md) next to the other
runnable examples. The discovery examples (etcd / nacos / polaris / zookeeper)
share the same application shape; only the registry in `provider/conf/dubbogo.yaml`
and `consumer/main.go` and the application name in `conf/app.properties` differ.

## Verification

The smoke test starts etcd and a provider, then runs a consumer that knows no
address: it resolves the provider from etcd and completes the Triple call. The
asserted round-trip proves registration and discovery both worked.

## Layout

```
examples/discovery-etcd/
├── idl/
│   ├── greet.proto             # protobuf IDL
│   ├── gen.sh                  # regenerates idl/proto/*.go from the IDL
│   └── proto/
│       ├── greet.pb.go             # protoc-generated messages (DO NOT EDIT)
│       └── greet.triple.go         # Triple-generated stubs (DO NOT EDIT)
├── provider/handler.go      # GreetProvider + Server bean (service registration; registry comes from conf/dubbogo.yaml)
├── provider/main.go         # gs.Run(); long-lived, registers into etcd
├── provider/conf/app.properties  # provider config (listen address + native config file)
├── provider/conf/dubbogo.yaml    # application name + etcd registry
├── consumer/main.go         # gs-wired consumer: starter's client + one reference bean; asserts and exits
├── consumer/conf/app.properties  # consumer config (HTTP server off + native config file)
├── consumer/conf/dubbogo.yaml    # application name + etcd registry
├── docker-compose.yml       # local etcd
└── scripts/smoke-test.sh    # smoke test: up etcd+provider, run consumer, tear down
```

## The discovery configuration

The registry is a dubbo-go native block, the same shape on both sides: each
process points `spring.dubbo.global.config-file` at its own `dubbogo.yaml`.

```yaml
dubbo:
  registries:
    etcdv3:
      protocol: etcdv3
      address: 127.0.0.1:2379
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
go run ./provider &           # long-lived, registers into etcd
go run ./consumer             # discovers via etcd and calls
```

Expected consumer output:

```
Response from discovered provider: Hello, Dubbo-Go!
```

Or the one-shot smoke test:

```bash
bash scripts/smoke-test.sh
```
