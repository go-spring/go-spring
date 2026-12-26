# Go-Spring Starters

[English](README.md) | [中文](README_CN.md)

本目录收录 Go-Spring 官方 starter —— 将第三方服务与框架接入 Go-Spring IoC 容器
及服务生命周期的集成模块。每个 starter 都是独立的 Go module。下面按领域归类，
方便你快速定位所需的 starter。

所有 starter 共同遵循的设计约束(形态、端口、driver 模式、多实例、fail-fast……）
见 [DESIGN_CN.md](DESIGN_CN.md)。各配置/发现/治理集成在真实后端上的验证程度见
[控制面支持矩阵](SUPPORT_CN.md)。

## 公司基线(聚合 / profile 类)

下面大多 starter 各接一个第三方能力。**聚合 / profile starter** 相反:它**组合**其它
starter,并通过它们的公开缝提供一整家组织的默认 —— 身份、wire/传播词表、错误词表、
标准 driver —— 让一个服务**空白导入一个模块 + 配一个前缀**即可再基线到公司约定。
`starter-luohua` 是参考实现(见 DESIGN §2.6)。

## Web / HTTP 框架

通过 Go-Spring 服务生命周期托管由应用提供的 Web 引擎。

| Starter | 底层库 | 说明 |
| --- | --- | --- |
| `starter-gin` | [gin-gonic/gin](https://github.com/gin-gonic/gin) | 多实例（`spring.gin.<name>`）：每个条目一个 `gs.Server` bean，由与条目同名的 `Server` bean 装配；路由和中间件归 Server bean |
| `starter-echo` | [labstack/echo](https://github.com/labstack/echo) | 多实例（`spring.echo.<name>`）：每个条目一个 `gs.Server` bean，由与条目同名的 `Server` bean 装配；路由和中间件归 Server bean |
| `starter-http/server` | Go `net/http` | 多实例（`spring.http.<name>`）：每个条目一个 `gs.Server` bean，由与条目同名的 `Server` bean 装配；外加安全中间件套件（`Authenticate` / `Authorize` / `CORS` / `CSRF`）。取代原内置的 `spring.http.server` |
| `starter-hertz` | [CloudWeGo Hertz](https://github.com/cloudwego/hertz) | 多实例（`spring.hertz.<name>`）：每个条目一个 `gs.Server` bean，由与条目同名的 `Server` bean 装配；路由和中间件归 Server bean |
| `starter-go-zero/rest` | [zeromicro/go-zero](https://github.com/zeromicro/go-zero) | 每进程一个 server（`spring.go-zero-rest`）：由名为 `go-zero-rest` 的 `Server` bean 装配；原生 `RestConf` 来自 go-zero 配置文件，原生 run option 由 Server bean 交给 `NewInstance` |
| `starter-goframe/http` | [gogf/gf](https://github.com/gogf/gf) | 多实例（`spring.goframe-http.<name>`，另有 `/tcp`、`/ws`、`/grpc`）：每个条目一个 `gs.Server` bean；由与条目同名的 `Server` bean 装配；原生代码选项由 Server bean 交给 `NewInstance` |
| `starter-kratos/http` | [go-kratos/kratos](https://github.com/go-kratos/kratos) | 多实例（`spring.kratos-http.<name>`）：每个条目一个 `gs.Server` bean；由与条目同名的 `Server` bean 装配；原生 `kratos.Option` 由 Server bean 交给 `NewInstance` |

## HTTP 客户端

把远程服务声明为接口,生成调用代码,再注入一个装配好的 `*http.Client`——服务
发现、负载均衡与韧性都已接入。

| Starter | 底层库 | 说明 |
| --- | --- | --- |
| `starter-http/client` | Go `net/http` + [`gs-http-gen`](../gs/gs-http-gen) | 声明式 HTTP 客户端(对标 OpenFeign / `@HttpExchange`):在同一个 `*http.Client` 背后接入发现 + 负载均衡 + 韧性 + 链路追踪透传 |

## RPC 客户端

| Starter | 底层库 | 说明 |
| --- | --- | --- |
| `starter-grpc/client` | [google.golang.org/grpc](https://pkg.go.dev/google.golang.org/grpc) | `grpc-client` dialer bean：`Client.Dial` 建立的连接由 discovery + 负载均衡链选端点，按 `grpc:<service>` 接受治理 |

## 配置中心

| Starter | 底层库 | 领域 |
| --- | --- | --- |
| `starter-config-apollo` | [apolloconfig/agollo/v4](https://github.com/apolloconfig/agollo) | Apollo 配置中心 |
| `starter-config-nacos` | [nacos-sdk-go/v2](https://github.com/nacos-group/nacos-sdk-go) | Nacos 配置中心 |
| `starter-config-consul` | [consul/api](https://github.com/hashicorp/consul) | Consul KV |
| `starter-config-etcd` | [etcd/client/v3](https://go.etcd.io/etcd) | etcd KV |
| `starter-config-vault` | [vault/api](https://github.com/hashicorp/vault) | Vault secret/配置 |
| `starter-config-k8s` | [client-go](https://github.com/kubernetes/client-go) | K8s ConfigMap/Secret |

## 服务发现 / 注册中心

把本实例注册进注册中心，和/或把服务名解析成实时端点。每个中心是
`${spring.discovery.<name>}` 下的一条，`backend` 选实现，客户端按实例名引用 bean
（`discovery: main`）。本实例自己的身份配在 `spring.registration.*` 下。发布生命周期本身——那个统一驱动所有中心的
`Server`——住在 [`cloud/discovery`](../cloud/discovery/README.md)；这里的
starter 只贡献各自的 `Registry`。

| Starter | 底层库 | 领域 |
| --- | --- | --- |
| `starter-discovery-consul` | [consul/api](https://github.com/hashicorp/consul) | Consul agent：注册（TTL 健康检查）+ 发现 |
| `starter-discovery-etcd` | [etcd/client/v3](https://go.etcd.io/etcd) | etcd KV：注册（lease）+ 发现（watch） |
| `starter-discovery-nacos` | [nacos-sdk-go/v2](https://github.com/nacos-group/nacos-sdk-go) | Nacos naming：注册 + 发现（push） |
| `starter-discovery-zookeeper` | [go-zookeeper/zk](https://github.com/go-zookeeper/zk) | ZooKeeper：注册（临时节点）+ 发现 |
| `starter-discovery-k8s` | [client-go](https://github.com/kubernetes/client-go) | K8s Service：**只做发现** —— 平台已经把每个 Pod 注册好了 |

## RPC 框架

纯 server 库：`NewServer(cfg, register, 原生 option...)` 返回一个 `gs.Server`，应用自己导出并在原生句柄上注册服务。不带中间件、注册中心接线或治理——用各框架自己的。

| Starter | 底层库 | 说明 |
| --- | --- | --- |
| `starter-grpc/server` | [google.golang.org/grpc](https://pkg.go.dev/google.golang.org/grpc) | 多实例（`spring.grpc.<name>`）：每个条目一个 `gs.Server` bean，由与条目同名的 `Server` bean 装配；注册服务和 option 归 Server bean |
| `starter-kitex` | [cloudwego/kitex](https://github.com/cloudwego/kitex) | 每进程一个 server（`spring.kitex`）：由名为 `kitex` 的 `Server` bean 装配；注册中心、TLS、tracer 和中间件都是 Server bean 交给 `NewInstance` 的原生 `server.Option` |
| `starter-thrift/server` | [Apache Thrift](https://thrift.apache.org/) | 多实例（`spring.thrift.<name>`）：每个条目一个基于 `TSimpleServer` 的 `gs.Server` bean，由与条目同名的 `Server` bean 装配；processor 归 Server bean |
| `starter-trpc` | [trpc-group/trpc-go](https://github.com/trpc-group/trpc-go) | 每进程一个 server（`spring.trpc`），配置全在原生 `trpc_go.yaml` 里；名为 `trpc` 的 `Server` bean 就是在"服务"，只调不服务的进程交付 `SetupFunc` |
| `starter-dubbo` | [dubbo-go/v3](https://pkg.go.dev/dubbo.apache.org/dubbo-go/v3) | 单实例（`spring.dubbo.global` + 原生 `dubbogo.yaml`），每个 `spring.dubbo.server.<name>` 条目一个 `gs.Server` bean；同时提供进程级 `*client.Client` |
| `starter-go-zero/zrpc` | [zeromicro/go-zero](https://github.com/zeromicro/go-zero) | 每进程一个 server（`spring.go-zero-zrpc`）：由名为 `go-zero-zrpc` 的 `Server` bean 装配；原生 `RpcServerConf` 来自 go-zero 配置文件，原生 gRPC option 由 Server bean 交给 `NewInstance` |
| `starter-goframe/grpc` | [gogf/gf](https://github.com/gogf/gf) | 多实例（`spring.goframe-grpc.<name>`）：每个条目一个 `gs.Server` bean；由与条目同名的 `Server` bean 装配；原生 `grpc.ServerOption` 由 Server bean 交给 `NewInstance` |
| `starter-kratos/grpc` | [go-kratos/kratos](https://github.com/go-kratos/kratos) | 多实例（`spring.kratos-grpc.<name>`）：每个条目一个 `gs.Server` bean；必填的 `RegisterFunc` 注册服务；原生 `kratos.Option` 来自可选的 `OptionsFunc` |

## WebSocket

框架自带的 WebSocket 传输。gorilla/websocket、coder/websocket 这类基础库不设 starter：
在自己的 `gs.Provide` 里建 upgrader，路由挂载在应用已有的 HTTP 服务上。

| Starter | 底层库 | 说明 |
| --- | --- | --- |
| `starter-goframe/ws` | [gogf/gf](https://github.com/gogf/gf) | 多实例（`spring.goframe-ws.<name>`）：每个条目一个 `gs.Server` bean；由与条目同名的 `Server` bean 装配 |
| `starter-kratos/ws` | [tx7do/kratos-transport](https://github.com/tx7do/kratos-transport) | 多实例（`spring.kratos-ws.<name>`）：每个条目一个 `gs.Server` bean；由与条目同名的 `Server` bean 装配；原生 `kratos.Option` 由 Server bean 交给 `NewInstance` |

## 数据库

| Starter | 底层库 | 领域 |
| --- | --- | --- |
| `starter-gorm-mysql` | [gorm](https://gorm.io/) | MySQL 关系型数据库（TiDB、OceanBase MySQL 模式同样适用 —— 二者均兼容 MySQL 线协议） |
| `starter-gorm-postgresql` | [gorm](https://gorm.io/) | PostgreSQL 关系型数据库 |
| `starter-gorm-sqlserver` | [gorm](https://gorm.io/) | Microsoft SQL Server 关系型数据库 |
| `starter-gorm-clickhouse` | [gorm](https://gorm.io/) | ClickHouse OLAP 列式数据库 |
| `starter-mongodb` | [mongo-driver/v2](https://go.mongodb.org/mongo-driver/v2) | MongoDB 文档数据库 |
| `starter-neo4j` | [neo4j-go-driver](https://github.com/neo4j/neo4j-go-driver) | Neo4j 图数据库 |
| `starter-elasticsearch` | [go-elasticsearch](https://github.com/elastic/go-elasticsearch) | Elasticsearch 搜索引擎 |
| `starter-tdengine` | [driver-go/v3 (taosWS)](https://github.com/taosdata/driver-go) | TDengine 时序数据库（websocket，零 CGO） |
| `starter-cassandra` | [gocql](https://github.com/gocql/gocql) | Cassandra / ScyllaDB 宽表数据库 |
| `starter-iotdb` | [iotdb-client-go/v2](https://github.com/apache/iotdb-client-go) | Apache IoTDB 2.x 表模型与树模型（原生会话池） |

## 缓存

| Starter | 底层库 | 说明 |
| --- | --- | --- |
| `starter-redigo` | [redigo](https://github.com/gomodule/redigo) | Redis 客户端（另一驱动实现） |
| `starter-bigcache` | [BigCache](https://github.com/allegro/bigcache) | 进程内、GC 友好的内存缓存 |

## 消息队列

| Starter | 底层库 | 领域 |
| --- | --- | --- |
| `starter-kafka` | [twmb/franz-go](https://github.com/twmb/franz-go) | Kafka |
| `starter-pulsar` | [apache/pulsar-client-go](https://github.com/apache/pulsar-client-go) | Apache Pulsar |
| `starter-rocketmq` | [rocketmq-client-go/v2](https://github.com/apache/rocketmq-client-go) | Apache RocketMQ 4.x/5.x（NameServer 协议）；自带 `messaging.Driver` |
| `starter-rabbitmq` | [amqp091-go](https://github.com/rabbitmq/amqp091-go) | RabbitMQ |
| `starter-nats` | [nats.go](https://github.com/nats-io/nats.go) | NATS 核心消息 + JetStream（纯 Go） |
| `starter-mqtt` | [eclipse/paho.golang](https://github.com/eclipse/paho.golang) | MQTT 5 |

## 对象存储

| Starter | 底层库 | 说明 |
| --- | --- | --- |
| `starter-s3` | [minio-go](https://github.com/minio/minio-go) | S3 协议 —— MinIO/AWS 原生，阿里云 OSS 与腾讯云 COS 走 S3 兼容端点（`bucket-lookup=path`） |

## 安全 / 授权

| Starter | 底层库 | 说明 |
| --- | --- | --- |
| `starter-casbin` | [Casbin](https://casbin.org) | 访问控制（RBAC/ABAC/ACL），enforcer 以 bean 形式注册 |
| `starter-oauth2-client` | [golang.org/x/oauth2](https://pkg.go.dev/golang.org/x/oauth2) | OAuth2 客户端：provider/registration 模型，client-credentials、authorization-code(PKCE)、refresh、device 四种 grant，请求受治理 |
| `starter-oauth2-resourceserver` | [golang-jwt/jwt/v5](https://pkg.go.dev/github.com/golang-jwt/jwt/v5) | OAuth2 资源服务器，JWT Bearer Token 校验为 `security.TokenValidator` |
| `starter-oauth2-authorization-server` | [golang-jwt/jwt/v5](https://pkg.go.dev/github.com/golang-jwt/jwt/v5) | OAuth2 授权服务器（Contributor），支持 PKCE/client_credentials/refresh/introspect/revoke 与 RFC 8414 元数据 |

## 并发

| Starter | 底层库 | 说明 |
| --- | --- | --- |
| `starter-ants` | [ants](https://github.com/panjf2000/ants) | 进程内、资源受限的 goroutine 协程池 |

## 邮件 / 通知

| Starter | 底层库 | 说明 |
| --- | --- | --- |
| `starter-mail` | [wneessen/go-mail](https://github.com/wneessen/go-mail) | SMTP 发信（HTML/附件/多收件人）；只发信，不含模板引擎 |
| `starter-migration-goose` | [goose](https://github.com/pressly/goose) | 启动期 goose schema 迁移，作用于任意 gorm `*gorm.DB`（只进不退、fail-fast） |
| `starter-webhook` | 仅标准库 | 聊天 webhook：generic + 钉钉/飞书/企微/Slack 载荷格式与 HMAC 加签，零第三方依赖 |

## 可观测 / 诊断

| Starter | 底层库 | 说明 |
| --- | --- | --- |
| `starter-otel` | [OpenTelemetry](https://opentelemetry.io/) | 统一可观测核心，构建共享的 Tracer/Meter Provider 并注册为 OTel 全局对象 |
| `starter-pprof` | Go `net/http/pprof` | 独立 HTTP 服务，暴露运行时性能剖析 |
