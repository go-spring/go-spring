# starter-s3

[English](README.md) | [中文](README_CN.md)

`starter-s3` provides S3-protocol object storage support for Go-Spring:
multi-instance `*minio.Client` beans with opt-in fail-fast startup probes (bucket
list), per-request instrumentation (the starter declares each call's identity;
the resilience layer emits the span + metrics + access log), resilience
(rate limit / circuit breaking / fault injection on the HTTP transport), and
per-instance health indicators. It is built on
[minio-go](https://github.com/minio/minio-go), so one config surface covers
every S3-compatible endpoint.

## Compatibility

- **Native**: MinIO, AWS S3.
- **S3-compatible endpoints**: Aliyun OSS (`oss-<region>.aliyuncs.com`,
  `bucket-lookup=path`), Tencent COS (`cos.<region>.myqcloud.com`,
  `bucket-lookup=path`), and other clouds exposing an S3 facade. Set
  `bucket-lookup=path` where the endpoint does not support
  virtual-host-style addressing; vendor-specific features outside the S3
  facade (e.g. OSS image processing sub-resources) are out of scope — use a
  custom driver for those.

## Installation

```bash
go get go-spring.org/starter-s3
```

## Quick Start

### 1. Import

```go
import _ "go-spring.org/starter-s3"
```

### 2. Configure

```properties
spring.s3.a.endpoint=127.0.0.1:9000
spring.s3.a.access-key-id=minioadmin
spring.s3.a.secret-access-key=minioadmin
spring.s3.a.region=us-east-1
spring.s3.a.use-ssl=false
spring.s3.a.bucket-lookup=auto
```

### 3. Inject

```go
type Service struct {
    Client *StarterS3.Client `autowire:"a"`
}
```

### 4. Use

```go
_, err := s.Client.PutObject(ctx, "bucket", "key",
    bytes.NewReader(data), int64(len(data)),
    minio.PutObjectOptions{ContentType: "text/plain"})
```

The wrapper is `*Client`, not the raw `*minio.Client`: `NewClient` is the only
constructor and the wrapper embeds the raw client, so its full SDK surface is
promoted unchanged and every call still flows through the declaration +
governance transport.

## Core Features

- **Multi-instance clients** — the `spring.s3` prefix names the implementation,
  so every `spring.s3.<name>` entry is its own bean with independent settings;
  there is no `backend` discriminator.
- **Fail-fast startup probe** — an opt-in (`ping=true`; off by default) `ListBuckets`
  round trip at boot catches wrong endpoints and rejected credentials before the
  first object operation.
- **Health indicator per instance** — the same probe is registered as
  `s3:<name>` and folded into `/readiness` by `starter-actuator` when
  imported.
- **Instrumentation** — the starter BUILDS each request's semantic identity
  (the resilience round-tripper's `operation` resolver) and passes it explicitly to
  the executor; the resilience layer on the
  same HTTP transport EMITS the signals from the one point that sees the whole
  call, retries included. One OTel client span (`db.system`/`db.operation`/
  `db.statement` attributes), the `db.client.operation.duration` histogram plus
  the `db.client.attempt.duration` histogram (attempt level — downstream latency
  per try, excluding backoff), and an access-log line (tag `_app_s3_access`).
  `db.system`/`db.operation` (the HTTP method) are bounded and become metric
  labels; `db.statement` (the URL path) is per-call detail and reaches the span
  and the log only, never a label. minio-go ships no OTel instrumentation of its
  own.
- **Resilience** — rate limiting, circuit breaking and fault injection are
  enforced on the client's HTTP transport through the executor built from the
  injected governance beans at construction; the resilience manager is required
  — the container always supplies it, so there is no unmanaged/observe-only fallback.

## Advanced Features

**Multiple clients** — configure additional entries and inject by name:

```properties
spring.s3.assets.endpoint=127.0.0.1:9000
spring.s3.assets.access-key-id=...
spring.s3.assets.secret-access-key=...
```

**Custom driver** — replace client assembly (e.g. to plug an IAM-role
credential provider or a custom `http.Transport`) by providing your own
`Driver` as a **named** container bean. The starter registers the bundled
`DefaultDriver` unconditionally; your bean coexists with it and overrides
nothing. Every entry whose `spring.s3.<name>.driver=<bean-name>` names your bean
is built through it. Leaving `driver` empty means the single `Driver` bean in
the container, which holds only while the bundled `DefaultDriver` is the only
one — once your bean exists, an empty key is a startup error, so set `driver`
on every instance that should use yours. The module registers its
implementation; the config selects which one is used:

```go
func init() {
    gs.Provide(func() StarterS3.Driver { return iamDriver{} }).Name("iam")
}
```

```properties
spring.s3.assets.driver=iam
```

**Connection pool** — the shared `pool` block other pooled starters bind, mapped
onto the client's HTTP transport:

```properties
spring.s3.assets.pool.max-active=20   # per-host ceiling on connections; beyond it requests wait
spring.s3.assets.pool.max-idle=10     # keep-alive depth per host; 0 parks nothing
```

`pool.max-lifetime` is accepted and dropped: net/http retires a connection by how
long it has sat idle (90s), never by total age. The pool's live counters are
reported through the shared `connpool.*` metrics tagged `pool="s3:<endpoint>"`.

## Design Notes

* **Credentials are static and required.** The bundled driver authenticates with a
  fixed access key/secret pair, and both keys are `expr`-required — a public
  (anonymous) bucket needs a custom `Driver`. Rotating credentials is a config
  change, not a runtime call.
* **No service discovery.** An S3 instance is one endpoint, not a discoverable
  service: unlike the database / message-queue clients there is no
  `service-name` / discovery quartet, and `lb://` does not apply.
* **Teardown drains the pool.** minio-go's client has no `Close`, so the
  instance's teardown is the starter's own: close the idle connections and release the
  resilience executor; the pool metrics are unregistered by the connpool observer's PreStop
  when shutdown begins.
* **minio-go's internal retry is turned off (process-wide).** minio-go has no
  per-client retry switch: `minio.MaxRetry` is a package-level var (10 by
  default) read on every request, and its retry loop wraps the client's
  transport — left on, a governance rejection (rate limit, open circuit, call
  timeout) is retried inside minio up to 10 times, each attempt re-entering the
  resilience stack. Retries belong to the governance configuration, so the
  starter sets `minio.MaxRetry = 1` in `init()`. This is process-wide and also
  applies to other minio clients in the process; code needing another value can
  set `minio.MaxRetry` in a later init or in `main`.
* **`bucket-lookup` spellings.** `virtual-host` is an alias of `dns` in minio-go
  v7.0.74; either value works and stays valid across 7.x.
