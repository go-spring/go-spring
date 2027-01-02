# Go-Spring Starters

[English](README.md) | [中文](README_CN.md)

This directory holds the official Go-Spring starters — integration modules that
wire third-party services and frameworks into the Go-Spring IoC container and
server lifecycle. Each starter is its own Go module. Below is a domain-based
overview to help you find the right one.

For the shared design constraints every starter follows (archetypes, ports,
driver mode, multi-instance, fail-fast, ...), see [DESIGN.md](DESIGN.md).
For how far each config/discovery/governance integration is verified on a real
backend, see the [control-plane support matrix](SUPPORT.md).

## Company baseline (aggregator / profile)

Most starters below integrate one third-party capability. An **aggregator /
profile starter** does the opposite: it *composes* other starters and supplies a
whole organization's defaults through their public seams — its identity,
wire/propagation vocabulary, error catalog and standard drivers — so a service
re-bases onto company conventions by blank-importing one module and setting one
config prefix. `starter-luohua` is the reference (see DESIGN §2.5).

## Web / HTTP Frameworks

Serve an application-provided web engine through the Go-Spring server lifecycle.

| Starter | Underlying library | Notes |
| --- | --- | --- |
| `starter-gin` | [gin-gonic/gin](https://github.com/gin-gonic/gin) | Multi-instance (`spring.gin.<name>`): one `gs.Server` bean per entry, assembled by the `Server` bean named after the entry; routes and middleware are the Server bean's |
| `starter-echo` | [labstack/echo](https://github.com/labstack/echo) | Multi-instance (`spring.echo.<name>`): one `gs.Server` bean per entry, assembled by the `Server` bean named after the entry; routes and middleware are the Server bean's |
| `starter-http/server` | Go `net/http` | Multi-instance (`spring.http.<name>`): one `gs.Server` bean per entry, assembled by the `Server` bean named after the entry; plus the security middleware kit (`Authenticate` / `Authorize` / `CORS` / `CSRF`). Replaces the former built-in `spring.http.server` |
| `starter-hertz` | [CloudWeGo Hertz](https://github.com/cloudwego/hertz) | Multi-instance (`spring.hertz.<name>`): one `gs.Server` bean per entry, assembled by the `Server` bean named after the entry; routes and middleware are the Server bean's |
| `starter-go-zero/rest` | [zeromicro/go-zero](https://github.com/zeromicro/go-zero) | One server per process (`spring.go-zero-rest`): assembled by the `Server` bean named `go-zero-rest`; the native `RestConf` comes from a go-zero config file, and native run options are handed to `NewInstance` by the Server bean |
| `starter-goframe/http` | [gogf/gf](https://github.com/gogf/gf) | Multi-instance (`spring.goframe-http.<name>`, also `/tcp`, `/ws`, `/grpc`): one `gs.Server` bean per entry; assembled by the `Server` bean named after the entry; native code options are handed to `NewInstance` by the Server bean |
| `starter-kratos/http` | [go-kratos/kratos](https://github.com/go-kratos/kratos) | Multi-instance (`spring.kratos-http.<name>`): one `gs.Server` bean per entry; assembled by the `Server` bean named after the entry; native `kratos.Option`s are handed to `NewInstance` by the Server bean |

## HTTP Client

Declare a remote service as an interface, generate the call sites, and inject an
assembled `*http.Client` with discovery, load balancing and resilience wired in.

| Starter | Underlying library | Notes |
| --- | --- | --- |
| `starter-http/client` | Go `net/http` + [`gs-http-gen`](../gs/gs-http-gen) | Declarative HTTP client (OpenFeign / `@HttpExchange` equivalent): discovery + load balancing + resilience + trace propagation behind one `*http.Client` |

## RPC Client

| Starter | Underlying library | Notes |
| --- | --- | --- |
| `starter-grpc/client` | [google.golang.org/grpc](https://pkg.go.dev/google.golang.org/grpc) | One `*Client` bean per `spring.grpc-client.<name>` entry: a discovery-routed entry registers its load-balancing chain at construction and is governed under `grpc:<service>` |

## Config Providers

| Starter | Underlying library | Domain |
| --- | --- | --- |
| `starter-config-apollo` | [apolloconfig/agollo/v4](https://github.com/apolloconfig/agollo) | Apollo config center |
| `starter-config-nacos` | [nacos-sdk-go/v2](https://github.com/nacos-group/nacos-sdk-go) | Nacos config center |
| `starter-config-consul` | [consul/api](https://github.com/hashicorp/consul) | Consul KV |
| `starter-config-etcd` | [etcd/client/v3](https://go.etcd.io/etcd) | etcd KV |
| `starter-config-vault` | [vault/api](https://github.com/hashicorp/vault) | Vault secret/config |
| `starter-config-k8s` | [client-go](https://github.com/kubernetes/client-go) | K8s ConfigMap/Secret |

## Service Discovery

Register this instance into a discovery center and/or resolve a service name into
live endpoints. Each center is one entry under `${spring.discovery.<name>}` whose
`backend` picks the implementation, and clients cite the resulting bean by its
instance name (`discovery: main`). This instance's own identity is configured
under `spring.registration.*`. The publication lifecycle itself — the single
`Server` that drives every center — lives in
[`cloud/discovery`](../cloud/discovery/README.md); these starters contribute
only the per-center `Registry`.

| Starter | Underlying library | Domain |
| --- | --- | --- |
| `starter-discovery-consul` | [consul/api](https://github.com/hashicorp/consul) | Consul agent: register (TTL check) + discover |
| `starter-discovery-etcd` | [etcd/client/v3](https://go.etcd.io/etcd) | etcd KV: register (lease) + discover (watch) |
| `starter-discovery-nacos` | [nacos-sdk-go/v2](https://github.com/nacos-group/nacos-sdk-go) | Nacos naming: register + discover (push) |
| `starter-discovery-zookeeper` | [go-zookeeper/zk](https://github.com/go-zookeeper/zk) | ZooKeeper: register (ephemeral node) + discover |
| `starter-discovery-k8s` | [client-go](https://github.com/kubernetes/client-go) | K8s Services: **discovery only** — the platform already registers every Pod |

## RPC Frameworks

Plain server libraries: `NewServer(cfg, register, native options...)` returns a
`gs.Server`; the application exports it and registers services on the native
handle. No middleware, registry wiring or governance — use the framework's own.

| Starter | Underlying library | Notes |
| --- | --- | --- |
| `starter-grpc/server` | [google.golang.org/grpc](https://pkg.go.dev/google.golang.org/grpc) | Multi-instance (`spring.grpc.<name>`): one `gs.Server` bean per entry, assembled by the `Server` bean named after the entry; service registration and options are the Server bean's |
| `starter-kitex` | [cloudwego/kitex](https://github.com/cloudwego/kitex) | One server per process (`spring.kitex`): assembled by the `Server` bean named `kitex`; registries, TLS, tracers and middleware are native `server.Option`s handed to `NewInstance` by the Server bean |
| `starter-thrift/server` | [Apache Thrift](https://thrift.apache.org/) | Multi-instance (`spring.thrift.<name>`): one `gs.Server` bean per entry around `TSimpleServer`, assembled by the `Server` bean named after the entry; the processor is the Server bean's |
| `starter-trpc` | [trpc-group/trpc-go](https://github.com/trpc-group/trpc-go) | One server per process (`spring.trpc`), configured entirely in a native `trpc_go.yaml`; a `Server` bean named `trpc` makes the process a server, and a process that only calls contributes nothing extra |
| `starter-dubbo` | [dubbo-go/v3](https://pkg.go.dev/dubbo.apache.org/dubbo-go/v3) | One process-level instance (`spring.dubbo.global` + a native `dubbogo.yaml`) plus one `gs.Server` bean per `spring.dubbo.server.<name>` entry; also provides the process-level `*client.Client` |
| `starter-go-zero/zrpc` | [zeromicro/go-zero](https://github.com/zeromicro/go-zero) | One server per process (`spring.go-zero-zrpc`): assembled by the `Server` bean named `go-zero-zrpc`; the native `RpcServerConf` comes from a go-zero config file, and native gRPC options are handed to `NewInstance` by the Server bean |
| `starter-goframe/grpc` | [gogf/gf](https://github.com/gogf/gf) | Multi-instance (`spring.goframe-grpc.<name>`): one `gs.Server` bean per entry; assembled by the `Server` bean named after the entry; native `grpc.ServerOption`s are handed to `NewInstance` by the Server bean |
| `starter-kratos/grpc` | [go-kratos/kratos](https://github.com/go-kratos/kratos) | Multi-instance (`spring.kratos-grpc.<name>`): one `gs.Server` bean per entry; a required `RegisterFunc` registers services; native `kratos.Option`s come from an optional `OptionsFunc` |

## WebSocket

Framework-owned WebSocket transports. For a plain library such as
gorilla/websocket or coder/websocket there is no starter: build the upgrader in
your own `gs.Provide` and mount routes onto an HTTP server the application
already runs.

| Starter | Underlying library | Notes |
| --- | --- | --- |
| `starter-goframe/ws` | [gogf/gf](https://github.com/gogf/gf) | Multi-instance (`spring.goframe-ws.<name>`): one `gs.Server` bean per entry; assembled by the `Server` bean named after the entry |
| `starter-kratos/ws` | [tx7do/kratos-transport](https://github.com/tx7do/kratos-transport) | Multi-instance (`spring.kratos-ws.<name>`): one `gs.Server` bean per entry; assembled by the `Server` bean named after the entry; native `kratos.Option`s are handed to `NewInstance` by the Server bean |

## Databases

| Starter | Underlying library | Domain |
| --- | --- | --- |
| `starter-gorm-mysql` | [gorm](https://gorm.io/) | MySQL relational database (also TiDB and OceanBase MySQL mode — both speak the MySQL wire protocol) |
| `starter-gorm-postgresql` | [gorm](https://gorm.io/) | PostgreSQL relational database |
| `starter-gorm-sqlserver` | [gorm](https://gorm.io/) | Microsoft SQL Server relational database |
| `starter-gorm-clickhouse` | [gorm](https://gorm.io/) | ClickHouse OLAP columnar database |
| `starter-mongodb` | [mongo-driver/v2](https://go.mongodb.org/mongo-driver/v2) | MongoDB document database |
| `starter-neo4j` | [neo4j-go-driver](https://github.com/neo4j/neo4j-go-driver) | Neo4j graph database |
| `starter-elasticsearch` | [go-elasticsearch](https://github.com/elastic/go-elasticsearch) | Elasticsearch search engine |
| `starter-gorm-sqlite` | [glebarez/sqlite](https://github.com/glebarez/sqlite) | SQLite (pure Go, in-process) via the gorm dialect family |
| `starter-milvus` | [milvus-sdk-go/v2](https://github.com/milvus-io/milvus-sdk-go) | Milvus vector database |
| `starter-tdengine` | [driver-go/v3 (taosWS)](https://github.com/taosdata/driver-go) | TDengine time-series database (websocket, zero CGO) |
| `starter-cassandra` | [gocql](https://github.com/gocql/gocql) | Cassandra / ScyllaDB wide-column database |
| `starter-iotdb` | [iotdb-client-go/v2](https://github.com/apache/iotdb-client-go) | Apache IoTDB 2.x table and tree models (native session pools) |

## Cache

| Starter | Underlying library | Notes |
| --- | --- | --- |
| `starter-redigo` | [redigo](https://github.com/gomodule/redigo) | Redis client (alternative driver) |
| `starter-bigcache` | [BigCache](https://github.com/allegro/bigcache) | In-process, GC-friendly in-memory cache |

## Object Storage

| Starter | Underlying library | Notes |
| --- | --- | --- |
| `starter-s3` | [minio-go](https://github.com/minio/minio-go) | S3 protocol — MinIO/AWS natively, Aliyun OSS & Tencent COS S3-compatible endpoints (`bucket-lookup=path`) |

## Message Queues

| Starter | Underlying library | Domain |
| --- | --- | --- |
| `starter-kafka` | [twmb/franz-go](https://github.com/twmb/franz-go) | Kafka |
| `starter-pulsar` | [apache/pulsar-client-go](https://github.com/apache/pulsar-client-go) | Apache Pulsar |
| `starter-rocketmq` | [rocketmq-client-go/v2](https://github.com/apache/rocketmq-client-go) | Apache RocketMQ 4.x/5.x via the NameServer protocol; ships a `messaging.Driver` |
| `starter-rabbitmq` | [amqp091-go](https://github.com/rabbitmq/amqp091-go) | RabbitMQ |
| `starter-nats` | [nats.go](https://github.com/nats-io/nats.go) | NATS core messaging + JetStream (pure Go) |
| `starter-mqtt` | [eclipse/paho.golang](https://github.com/eclipse/paho.golang) | MQTT 5 |

## Task Queues / Scheduling

| Starter | Underlying library | Domain |
| --- | --- | --- |
| `starter-asynq` | [hibiken/asynq](https://github.com/hibiken/asynq) | Redis-backed task queue (client producer + server worker, split directions) |
| `starter-xxljob` | stdlib only | xxl-job executor (registry/run/kill/log protocol, hand-rolled) |

## Security / Authorization

| Starter | Underlying library | Notes |
| --- | --- | --- |
| `starter-casbin` | [Casbin](https://casbin.org) | Access control (RBAC/ABAC/ACL); enforcer registered as a bean |
| `starter-oauth2-client` | [golang.org/x/oauth2](https://pkg.go.dev/golang.org/x/oauth2) | OAuth2 client: provider/registration model, client-credentials, authorization-code (PKCE), refresh and device grants, governed calls |
| `starter-oauth2-resourceserver` | [golang-jwt/jwt/v5](https://pkg.go.dev/github.com/golang-jwt/jwt/v5) | OAuth2 resource server; JWT bearer-token verification as a `security.TokenValidator` |
| `starter-oauth2-authorization-server` | [golang-jwt/jwt/v5](https://pkg.go.dev/github.com/golang-jwt/jwt/v5) | OAuth2 authorization server (Contributor); PKCE, client_credentials, refresh, introspect, revoke and RFC 8414 metadata |

## Concurrency

| Starter | Underlying library | Notes |
| --- | --- | --- |
| `starter-ants` | [ants](https://github.com/panjf2000/ants) | In-process, resource-bounded goroutine pool |

## Mail / Notification

| Starter | Underlying library | Notes |
| --- | --- | --- |
| `starter-mail` | [wneessen/go-mail](https://github.com/wneessen/go-mail) | SMTP mailer (HTML/attachments/multi-recipient); send-only, no template engine |
| `starter-migration-goose` | [goose](https://github.com/pressly/goose) | Goose schema migrations at startup over any gorm `*gorm.DB` (forward-only, fail-fast) |
| `starter-webhook` | stdlib only | Chat webhooks: generic + DingTalk/Feishu/WeCom/Slack payload formats, HMAC signing, zero dependencies |

## Observability / Diagnostics

| Starter | Underlying library | Notes |
| --- | --- | --- |
| `starter-otel` | [OpenTelemetry](https://opentelemetry.io/) | Unified observability core; builds shared Tracer/Meter providers as OTel globals |
| `starter-pprof` | Go `net/http/pprof` | Dedicated HTTP server exposing runtime profiles |
