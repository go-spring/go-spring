# starter-elasticsearch

[English](README.md) | [中文](README_CN.md)

`starter-elasticsearch` provides an Elasticsearch client wrapper based on the
official [go-elasticsearch](https://github.com/elastic/go-elasticsearch) client.
Use it to integrate Elasticsearch in Go-Spring applications.

## Installation

```bash
go get go-spring.org/starter-elasticsearch
```

## Quick Start

### 1. Import the `starter-elasticsearch` Package

Refer to the [main.go](examples/basic/main.go) file.

```go
import _ "go-spring.org/starter-elasticsearch"
```

### 2. Configure the Elasticsearch Instance

Add Elasticsearch configuration in your project's [configuration file](examples/basic/conf/app.properties), for examples/basic/:

```properties
spring.elasticsearch.docs.addresses=http://127.0.0.1:9200
```

### 3. Inject the Elasticsearch Instance

Refer to the [main.go](examples/basic/main.go) file.

```go
import StarterElasticsearch "go-spring.org/starter-elasticsearch"

type Service struct {
    ES *StarterElasticsearch.Client `autowire:"docs"` // the API tree + lifecycle, not the raw client
}
```

### 4. Use the Elasticsearch Instance

Refer to the [main.go](examples/basic/main.go) file.

```go
res, err := s.ES.Index("index", strings.NewReader(`{"title":"hello"}`), s.ES.Index.WithDocumentID("1"))
res, err := s.ES.Get("index", "1")
res, err := s.ES.Search(s.ES.Search.WithIndex("index"), s.ES.Search.WithBody(query))
```

## Core Features

The [main.go](examples/basic/main.go) file demonstrates the following core Elasticsearch features:

* **Cluster Info**: verify connectivity to the cluster with `Info`.
* **Index a document**: store a JSON document with `Index`, using `WithRefresh` to make it immediately searchable.
* **Get a document**: retrieve a document by ID with `Get`.
* **Search documents**: query documents with `Search` using a `match` query.

## Advanced Features

* **Supports multiple Elasticsearch instances**: The `spring.elasticsearch` prefix
  names the implementation, so every entry under `spring.elasticsearch.<name>` is
  an instance; reference them by name in your project. There is no `backend`
  discriminator.
* **Support Elasticsearch extensions**: You can extend Elasticsearch functionality by implementing the `Driver`
  interface — see the `examples/driver/` implementation `AnotherESDriver`.
* **Observability**: the starter only DECLARES what each request is — the
  `db.system`/`db.operation` vocabulary plus the URL path, put on the request
  context by the transport stack. The resilience layer EMITS every signal from
  that declaration: the one client span, the call-level `db.client.operation.duration`
  and attempt-level `db.client.attempt.duration` histograms, the in-flight
  `db.client.active_requests` gauge, and the single `_app_elasticsearch_access`
  access log. All ride the OpenTelemetry globals that `starter-otel` installs;
  when `starter-otel` is absent those globals are no-ops, so it stays a
  zero-config opt-in.
* **Service discovery**: set `service-name` on an instance to resolve its node
  addresses through a registered discovery backend instead of the static
  `addresses` list. Each discovered `host:port` endpoint is turned into a node
  address using `discovery-scheme` (default `http`). Select the backend with
  `discovery` — there is no default backend and no family-wide fallback; a
  company contributes a `discovery.Discovery` bean under that name (for
  example `examples/discovery/discovery.go` registers the bean `default`).

  ```properties
  spring.elasticsearch.disc.discovery=default
  spring.elasticsearch.disc.service-name=es-cluster
  spring.elasticsearch.disc.discovery-scheme=http
  ```

  At construction the driver resolves the service once to seed the client and
  fail fast when the service has no endpoints; afterwards every retry round
  picks a live endpoint from the governed loadbalance chain, so an instance
  joining or leaving — or a whole cluster's addresses being republished —
  takes effect without a restart.

* **Connection pool** — each instance owns its pool, never the process-global
  `http.DefaultTransport`, and configures it through the shared `pool` block:

  ```properties
  spring.elasticsearch.docs.pool.max-active=20   # per-node ceiling on connections; beyond it requests wait
  spring.elasticsearch.docs.pool.max-idle=10     # keep-alive depth per node; 0 parks nothing
  ```

  `pool.max-lifetime` is accepted and not applied: net/http retires a connection by
  how long it has sat idle (90s), never by total age.

## Design Notes

* **Startup probing is opt-in.** Setting `ping=true` runs one `Info` probe during
  construction and fails startup on a bad address, certificate or credential;
  the health indicator and that probe share the same `HealthCheck`. The default
  is off, so a backend that is not up yet does not block startup and
  connectivity problems surface on first use.
* **At least one provisioning source.** The node list comes from `addresses`,
  `cloud-id` or `service-name`; leaving all three empty fails startup.
  `cloud-id` takes precedence over `addresses` when both are set.
* **`Close` is real.** `Client.Close` releases the executor, closes idle
  connections of the client-owned pool, and closes the underlying client; the
  destroy callback points at it.
* **A custom `Driver` is selected by name, per instance.** The starter always
  registers its bundled `DefaultDriver`; an empty `driver` key means the single
  `Driver` bean in the container, so once the application registers its own it
  must name that bean and set `spring.elasticsearch.<name>.driver` on every
  instance built through it — leaving the key empty is a startup ambiguity error.
  A custom driver should delegate to the bundled `DefaultDriver` to keep
  per-instance behaviour. Transport wrapping (e.g. an
  APM/OTel transport) belongs in the driver's `CreateClient`; the base transport
  stays plain `net/http`, so an app that never imports `starter-otel` pays nothing.

