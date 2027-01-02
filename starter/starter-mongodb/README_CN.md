# starter-mongodb

[English](README.md) | [中文](README_CN.md)

`starter-mongodb` 提供了基于 go.mongodb.org/mongo-driver/v2 的 MongoDB 客户端封装，
方便在 Go-Spring 服务中快速集成和使用 MongoDB。

## 安装

```bash
go get go-spring.org/starter-mongodb
```

## 快速开始

### 1. 引入 `starter-mongodb` 包

参见 [main.go](examples/basic/main.go) 文件。

```go
import _ "go-spring.org/starter-mongodb"
```

### 2. 配置 MongoDB 实例

在项目的[配置文件](examples/load/conf/app.properties)中，在 `spring.mongodb.<name>`
下定义一个或多个具名实例，比如：

```properties
spring.mongodb.a.uri=mongodb://127.0.0.1:27017
spring.mongodb.b.uri=mongodb://127.0.0.1:27017
```

### 3. 注入 MongoDB 实例

参见 [main.go](examples/basic/main.go) 文件。每个具名实例都会以该名称注册为一个
`*StarterMongoDB.Client` bean，按名称注入所需实例即可。这个 client 是包在
`*mongo.Client` 外面的治理 wrapper：`Database` / `Collection` 也是 wrapper 类型，
每个命令方法都走治理 executor（超时、重试、熔断、限流、放火），并发射本家族统一的
`db.*` 信号。wrapper 没覆盖的驱动面（索引、GridFS、change stream）通过 `Raw()` 取得。

```go
import StarterMongoDB "go-spring.org/starter-mongodb"

type Service struct {
    Mongo *StarterMongoDB.Client `autowire:"a"`
}
```

### 4. 使用 MongoDB 实例

参见 [main.go](examples/basic/main.go) 文件。

```go
coll := s.Mongo.Database("test").Collection("kv")
_, err := coll.InsertOne(ctx, bson.M{"key": "key", "value": "value"})
sr, err := coll.FindOne(ctx, bson.M{"key": "key"}) // 命令在此处执行；ErrNoDocuments 以 err 返回
if err == nil {
    err = sr.Decode(&res)
}
```

有两处刻意区别于原生驱动：返回结果持有者的方法（`FindOne`、`FindOneAnd*`、`RunCommand`、
`Distinct`）把持有者里的错误一并返回，治理拒绝不会被误认为空结果；写操作默认永不被治理层
重跑，除非实例设置 `retry-writes=true`（驱动自己的 retryable writes 在服务端幂等，治理重跑
不是）。事务内同样不重跑。见 [USAGE_CN.md](USAGE_CN.md) §2。

## 核心功能

[main.go](examples/basic/main.go) 端到端演示了三个核心 MongoDB 操作：

* **InsertOne** —— 插入文档并校验返回的 `InsertedID`。
* **FindOne** —— 读取文档并断言字段值。
* **UpdateOne** —— 通过 `$set` 更新字段，断言 `ModifiedCount == 1`，再次读取确认新值。

## 高级功能

* **多 MongoDB 实例**：`spring.mongodb` 前缀即实现名，因此每个
  `spring.mongodb.<name>` 条目都会成为一个独立配置的 `*StarterMongoDB.Client` bean，
  按名称注入即可访问不同的集群或数据库；没有 `backend` 判别字段。

* **逐命令治理**：mongo v2 驱动没有逐命令 hook，所以 starter 用和其他 client starter
  一样的方式接治理——由我们持有这次调用。`Client` / `Database` / `Collection` / `Cursor`
  都是 wrapper 类型，每个方法把 SDK 调用放进 chain（`run.go`），超时、重试、熔断、限流、
  放火都在那里，对每个后端一视同仁。executor 通过 `outbound.Runtime.ExecutorFor` 按实例
  标签（`mongodb:<service-name 或 uri>`）解析，规则、熔断器和限流器状态都按它归档。
  寻址仍留在建连层：副本集的 server selection 是驱动自己的事，端点选择走 dialer（见下文
  服务发现）。

  因为驱动语义的要求，内置两条重试护栏：写操作默认永不被治理层重跑，除非
  `retry-writes=true`；事务内不重跑任何操作（驱动会自己重跑整个事务回调）。读操作按配置
  的策略走。

  凡走 `Raw()` 的调用既不治理也不观测。

* **可观测**：每个被包装的命令都为框架唯一的发射器声明一个 `db` operation——一个以服务端
  命令命名的 span（`find`、`insert`、`getMore`……）、`db.client.*` 指标、一条
  `_app_mongodb_access` 访问日志——使用家族统一词汇：有界的 `db.system` + `db.operation`
  标签，命名空间作为 `db.statement` 只进 span 与日志（绝不进指标标签）。信号经
  `starter-otel` 安装的 OpenTelemetry 全局落地；未引入时为 no-op。只有你发起的调用会被
  观测——驱动自己的内部命令（`hello`、心跳）不会。

* **服务发现**：在实例上设置 `service-name` 后，地址将通过已注册的 discovery 后端解析，
  而非直接使用 URI 中的 host。框架会注入一个基于 discovery `Resolver`（由治理层的
  `loadbalance.Chain` 在每次新建连接时 `Pick`）的 dialer，于是每条新建连接都会连到当前
  存活的实例，地址变更无需重建客户端即可生效。
  用 `discovery` 选择后端（必填，无默认后端），值是已注册的 `discovery.Discovery` bean 的
  名字；公司用自己的 discovery 适配器注册一次该 bean 即可，例如
  `gs.Provide(func() (discovery.Discovery, error) { ... }).Name("default")`，实例配置写
  `discovery=default`。在 mesh 模式（`mesh.Enabled()`）下由 sidecar 接管服务发现与负载均衡，
  此时会跳过 `service-name`，直接拨号到 URI 中的 host。

  ```properties
  spring.mongodb.disc.uri=mongodb://nonexistent.invalid:27017/?directConnection=true
  spring.mongodb.disc.discovery=default
  spring.mongodb.disc.service-name=mongo-cluster
  ```

  注意：这会绕过 MongoDB 自身的副本集 / mongos 拓扑发现——驱动直接连命名服务给出的地址。
  当目标是"经公司命名服务寻址"时使用；若要让驱动依据 URI 自行管理拓扑，请留空 `service-name`。

