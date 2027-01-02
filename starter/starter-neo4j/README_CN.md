# starter-neo4j

[English](README.md) | [中文](README_CN.md)

> 该项目已经正式发布，欢迎使用！

`starter-neo4j` 提供了基于官方 neo4j-go-driver 的 Neo4j 客户端封装，
方便在 Go-Spring 服务中快速集成和使用 Neo4j 图数据库。

## 安装

```bash
go get go-spring.org/starter-neo4j
```

## 快速开始

### 1. 引入 `starter-neo4j` 包

参见 [main.go](examples/basic/main.go) 文件。

```go
import _ "go-spring.org/starter-neo4j"
```

### 2. 配置 Neo4j 实例

在项目的[配置文件](examples/load/conf/app.properties)中添加 Neo4j 配置，比如：

```properties
spring.neo4j.graph.uri=bolt://127.0.0.1:7687
spring.neo4j.graph.username=neo4j
spring.neo4j.graph.password=password
```

### 3. 注入 Neo4j 实例

参见 [main.go](examples/basic/main.go) 文件。

```go
import StarterNeo4j "go-spring.org/starter-neo4j"

type Service struct {
    Neo4j *StarterNeo4j.Client `autowire:"graph"` // 受治理的 wrapper；Raw() 取回驱动
}
```

### 4. 使用 Neo4j 实例

参见 [main.go](examples/basic/main.go) 文件。

```go
res, err := StarterNeo4j.ExecuteQuery(ctx, s.Neo4j,
    "MATCH (p:Person {name: $name}) RETURN p.age AS age",
    map[string]any{"name": "alice"},
    neo4j.EagerResultTransformer)
```

## 核心功能

[main.go](examples/basic/main.go) 文件演示了以下核心 Neo4j 功能：

* **创建节点**：使用 `MERGE ... SET` 创建或更新带属性的节点。
* **查询节点**：使用 `MATCH` 读取节点并检查其属性。
* **关系**：在两个节点之间创建 `KNOWS` 关系并统计数量。

## 治理

驱动没有逐命令的 hook，所以 wrapper 类型就是那条缝：
`Client` → `NewSession` → `Session` / `Transaction` / `ExplicitTransaction` / `Result`，
每个方法都把自己的驱动调用放进治理链（超时、限流、熔断、重试、故障注入），并由链发射 span、
`db.client.*` 指标与访问日志。一律不内嵌——裸驱动、裸 session、裸 result 只能经 `Raw()`
拿到，经它们发出的调用不受治理。重试只看一条规则：事务内的调用（managed transaction、
explicit transaction 的一条消息）和结果取数，治理层绝不重跑；auto-commit 语句（可能写库）只有实例设
`retry-writes=true` 时才按配置策略重试。

## 高级功能

* **支持多 Neo4j 实例**：`spring.neo4j` 前缀即实现名，因此
  `spring.neo4j.<name>` 下每个条目都是一个实例，在项目中使用 name 引用即可；
  没有 `backend` 判别字段。
* **支持 Neo4j 扩展**：可以通过实现 `Driver` 接口来扩展 Neo4j 功能，参见 `examples/driver/main.go` 中的 `AnotherNeo4jDriver` 实现。
* **服务发现**：在实例上设置 `service-name` 后，将通过已注册的 discovery 后端解析**路由种子地址**，
  而非直接使用 URI 中的 host。种子在构造期拼接进 URI 的 host；随后驱动从它读取 routing table
  并自行选择服务器，同一个 resolver 继续作为驱动的 `AddressResolver` 兜底，用于路由表重建。
  用 `discovery` 选择后端；公司只需贡献一个 `discovery.Discovery` bean（见 `examples/discovery/discovery.go`）。

  ```properties
  spring.neo4j.disc.uri=neo4j://0.0.0.0:0
  spring.neo4j.disc.username=neo4j
  spring.neo4j.disc.password=password
  spring.neo4j.disc.discovery=default
  spring.neo4j.disc.service-name=neo4j-cluster
  ```

  `service-name` 要求 routing scheme（`neo4j`、`neo4j+s`、`neo4j+ssc`）；与直连 scheme
  （`bolt`、`bolt+s`、`bolt+ssc`）组合会在绑定期被拒绝，因为直连驱动会把种子固化成唯一地址。
  这不是客户端负载均衡：集群（或 Neo4j 4.0+ 单机，同样提供 routing table）的均衡由驱动完成；
  同一名字下互相独立的实例**不会**被驱动均衡——应在其前面放 VIP/L4，或将它们组成集群。
* **TLS**：加密与对端名校验由 URI scheme（`neo4j+s`/`bolt+s` 加密并校验拨号主机；`+ssc`
  是唯一跳过校验的 scheme）与拨号主机决定。`tls` 块里实际生效的只有 `ca-file` 与
  `cert-file`/`key-file`（信任库与客户端证书）；`tls.enabled` 是占位，`tls.server-name` /
  `tls.insecure-skip-verify` 在绑定期被拒绝——驱动每次连接都会覆写这两个字段。

## 可观测

neo4j-go-driver 使用二进制 Bolt 协议，**没有官方的 OpenTelemetry instrumentation**，
也没有类似 SQL/MongoDB 驱动的 command-monitor 钩子——所以观测与治理同走 wrapper。
每次受治理调用都**声明**自己是什么（`run.go`）：操作名（`executeQuery`、`executeRead`、
`executeWrite`、`run`、`pull`、`begin`、`commit`、`verifyConnectivity`）、`db.system`/
`db.operation` 标签，以及有语句的调用把 Cypher 文本作为 `db.statement` span/日志细节。
信号本身由 resilience 层发射——它是 executor 链条上唯一看得见整次调用（含重试）的点——
所以除 call 级 `db.client.operation.duration` 直方图外，每次调用还多一条 attempt 级的
`db.client.attempt.duration` 直方图，另有 `db.client.active_requests` gauge 与 tag 为
`_app_neo4j_access` 的访问日志。未导入 starter-otel 时全部为空操作。只有经 `Raw()`
发出的调用会绕过它。

