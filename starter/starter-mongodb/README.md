# starter-mongodb

[English](README.md) | [中文](README_CN.md)

`starter-mongodb` provides a MongoDB client wrapper based on
go.mongodb.org/mongo-driver/v2 for Go-Spring applications.

## Installation

```bash
go get go-spring.org/starter-mongodb
```

## Quick Start

### 1. Import the `starter-mongodb` Package

```go
import _ "go-spring.org/starter-mongodb"
```

### 2. Configure the MongoDB Instances

Define one or more named instances under `spring.mongodb.<name>` in your
project's [configuration file](examples/load/conf/app.properties):

```properties
spring.mongodb.a.uri=mongodb://127.0.0.1:27017
spring.mongodb.b.uri=mongodb://127.0.0.1:27017
```

### 3. Inject the MongoDB Instance

Each named instance is registered as a `*StarterMongoDB.Client` bean under that name; inject the one you need by name. The client is a governed wrapper over `*mongo.Client`: `Database` and `Collection` are wrapper types too, and every command method runs through the governance executor (timeout, retry, breaker, rate limit, fault injection) and emits the family's `db.*` signals. The driver surface is reached through `Raw()` where the wrapper stops (indexes, GridFS, change streams).

```go
import StarterMongoDB "go-spring.org/starter-mongodb"

type Service struct {
    Mongo *StarterMongoDB.Client `autowire:"a"`
}
```

### 4. Use the MongoDB Instance

```go
coll := s.Mongo.Database("test").Collection("kv")
_, err := coll.InsertOne(ctx, bson.M{"key": "key", "value": "value"})
sr, err := coll.FindOne(ctx, bson.M{"key": "key"}) // the command runs here; ErrNoDocuments comes back as err
if err == nil {
    err = sr.Decode(&res)
}
```

Two things differ from the raw driver on purpose: methods that return a result holder (`FindOne`, `FindOneAnd*`, `RunCommand`, `Distinct`) return the holder's error alongside it, so a governance rejection is never mistaken for a nil result; and writes are never re-run by the governance layer unless the instance sets `retry-writes=true` (the driver's own retryable writes are server-idempotent, a governance retry would not be). Inside a transaction nothing is re-run either. See [USAGE.md](USAGE.md) §2.

## Core Features

The [main.go](examples/basic/main.go) exercises three core MongoDB operations end-to-end:

* **InsertOne** — insert a document and verify `InsertedID` is returned.
* **FindOne** — read the document back and assert the field value.
* **UpdateOne** — `$set` a field, assert `ModifiedCount == 1`, then re-read to confirm the new value.

## Advanced Features

* **Multiple MongoDB instances**: The `spring.mongodb` prefix names the
  implementation, so every `spring.mongodb.<name>` entry becomes an independently
  configured `*StarterMongoDB.Client` bean; inject them by name to talk to
  different clusters or databases. There is no `backend` discriminator.

* **Governance, per command**: the mongo driver v2 exposes no per-command
  hook, so the starter reaches governance the way the other client starters do
  — by owning the call. `Client` / `Database` / `Collection` / `Cursor` are
  wrapper types; each method places its SDK call inside the chain (`run.go`),
  which is where timeout, retry, breaker, rate limit and fault injection live
  for every other backend. The executor is resolved through
  `outbound.Runtime.ExecutorFor` under the instance's label
  (`mongodb:<service-name or uri>`); rules, breaker and limiter state key on it.
  Addressing stays at the dial layer: a replica set's server selection is the
  driver's own, so endpoint selection rides the dialer (see discovery below).

  Two retry guards are built in because the driver's semantics demand them: a
  write is never re-run by the governance layer unless `retry-writes=true`, and
  nothing is re-run inside a transaction (the driver re-runs the whole
  transaction callback itself). Reads follow the configured policy.

  Whatever goes through `Raw()` is neither governed nor observed.

* **Observability**: every wrapped command declares a `db` operation for the
  framework's single emitter — one span named after the server command
  (`find`, `insert`, `getMore`, ...), `db.client.*` metrics, and an
  `_app_mongodb_access` access log — with the family's vocabulary: bounded
  `db.system` + `db.operation` labels, the namespace as `db.statement` on the
  span and log only (never a metric label). Signals ride the OpenTelemetry
  globals that `starter-otel` installs; without it they are no-ops. Only the
  calls you make are observed — the driver's own housekeeping commands
  (`hello`, heartbeats) are not.

* **Service discovery**: set `service-name` on an instance to resolve its address
  through a registered discovery backend instead of the URI hosts. A
  Resolver-backed dialer (the governance `loadbalance.Chain` picks on each new
  connection) is injected as the client's dialer, so each new connection reaches
  a currently-live instance and address changes take effect without rebuilding
  the client. Select the backend with `discovery` (required — there is no default
  backend); the value is the bean name of a registered `discovery.Discovery`
  bean. A company registers its naming service by providing that bean, e.g.
  `gs.Provide(func() (discovery.Discovery, error) { ... }).Name("default")`,
  and the instance sets `discovery=default`. In mesh mode (`mesh.Enabled()`) the
  sidecar owns discovery+LB, so `service-name` is skipped and the URI hosts are
  dialed directly.

  ```properties
  spring.mongodb.disc.uri=mongodb://nonexistent.invalid:27017/?directConnection=true
  spring.mongodb.disc.discovery=default
  spring.mongodb.disc.service-name=mongo-cluster
  ```

  Note: this bypasses MongoDB's own replica-set / mongos topology discovery — the
  driver dials whatever the naming service hands out. Use it when the intent is
  "reach the service via the company naming service"; leave `service-name` empty
  to let the driver manage topology from the URI.

