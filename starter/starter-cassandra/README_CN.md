# starter-cassandra

[English](README.md) | [中文](README_CN.md)

`starter-cassandra` 基于官方 [gocql](https://github.com/gocql/gocql) 驱动为
Go-Spring 提供 Cassandra / ScyllaDB 支持（两者都说 CQL 原生协议）：多实例
session bean、可选 fail-fast 启动探针、韧性守卫的 `Exec` 助手、每实例健康指
示器，可选 PasswordAuthenticator 与 TLS。

## 安装

```bash
go get go-spring.org/starter-cassandra
```

## 快速开始

### 1. 导入

```go
import _ "go-spring.org/starter-cassandra"
```

### 2. 配置

```properties
spring.cassandra.a.hosts=127.0.0.1
spring.cassandra.a.keyspace=demo
spring.cassandra.a.consistency=local-quorum

# 认证 + TLS（可选）
# spring.cassandra.a.username=cassandra
# spring.cassandra.a.password=cassandra
# spring.cassandra.a.tls.enabled=true
# spring.cassandra.a.tls.ca-file=/etc/certs/ca.pem
```

前缀即实现名：每个 `spring.cassandra.<name>` 条目都是一个实例，没有 `backend` 判别字段。

### 3. 注入

```go
type Service struct {
    Client *StarterCassandra.Client `autowire:"a"`
}
```

### 4. 使用

```go
// 守卫路径：韧性（限流/熔断）。语句的 span、指标与 access log 由此处声明，由韧性层发射。
err := s.Client.Exec(ctx, "INSERT INTO demo.greetings (id, message) VALUES (?, ?)", 1, "hello")

// 守卫查询路径：句柄是策展的（ctx-first，无裸驱动逃生口）
var msg string
err = s.Client.Query("SELECT message FROM demo.greetings WHERE id = ?", 1).
    Scan(ctx, &msg)
```

## 核心特性

- **多实例客户端** — 每个 `spring.cassandra.<name>` 条目都是独立 bean，拥有各自的配置。
- **fail-fast 启动探针 + 健康指示器** — `HealthCheck`（一次 `system.local` 扫描）
  在启动期执行（opt-in：`ping=true`；默认关闭），`cassandra:<name>` 指示器供
  `starter-actuator` 聚合（`health=false` 可跳过），二者都委托给同一实现。
- **守卫的 Exec** — 同步语句与 batch 走治理执行器；守卫的 `Query` 包装同样覆盖
  `Iter`/`Scan`，且配置方法链式调用不丢防护。`Iter` 返回受治理的 `*Iterator`，
  后续每一页都是一次独立的治理调用，翻页同样被覆盖（每页一次限流计费、熔断采样和 span）。
- **接触点** — 种子列表引导驱动自身的拓扑发现；条目可带端口（`host:9042`），
  省略端口时使用 `port`（默认 9042）。种子列表来自 `hosts`，或来自经服务发现
  解析的 `service-name`。

## 可观测性

`gocql` 不提供官方 OpenTelemetry 插桩。本 starter 因此只声明每条语句是什么
（守卫层的 `op`）：操作名、`db.system`/`db.operation` 标签，以及作为 `db.statement`
span/log 明细的 CQL 文本。信号本身由韧性层发射——执行器链上唯一能看到整次调用
（含重试）的位置，因此除调用级 `db.client.operation.duration` 直方图外，每次调用还
上报一个尝试级 `db.client.attempt.duration`：access log 的 tag 为 `_app_cassandra_access`。
不 import `starter-otel` 时，这一切都是 no-op。

## 高级特性

**多客户端** — 配置更多条目并按名注入：

```properties
spring.cassandra.main.hosts=10.0.0.1,10.0.0.2
spring.cassandra.main.keyspace=prod
spring.cassandra.analytics.hosts=10.0.1.1
```

**服务发现** — 不给 `hosts`，而是给出服务名和解析它的发现后端：

```properties
spring.cassandra.main.service-name=cassandra
spring.cassandra.main.discovery=static
# 可选：按传输 scheme 收窄
# spring.cassandra.main.scheme=tls
```

服务在构造期解析，得到 session 的接触点（跳过 disabled 端点）；之后拓扑由 gocql
从 ring 的 gossip 自行维护。这是种子解析，不是负载均衡：直连模式的接触点在构造期
固定，节点更替归 ring 管。如果入口地址本身需要运行期变化，就用 proxy 模式——那里
入口会在每次拓扑刷新时重新解析，发现快照（或 DNS）变化无需重建 session 即可收敛。
发现快照是缓存读；DNS 名走 TTL 缓存（`proxy-dns-ttl`，默认 30s，0 关闭缓存），因此一次刷新不会
退化成按节点的逐个查询。`proxy-resolve-timeout`（默认 1s）约束单次解析。`hosts` 与
`service-name` 同时配置时，进程内发现优先、`hosts` 被忽略并打一条告警；mesh
模式下 sidecar 拥有发现，`service-name` 被忽略、`hosts` 必须携带 sidecar 地址。

**代理入口（proxy 模式）** — 当 `hosts`（或 `service-name` 解析出的唯一端点）
指向的是代理而不是 Cassandra 节点时（VIP、网关、Stargate/cql-proxy 等），设
`proxy=true`：

```properties
spring.cassandra.main.hosts=cassandra-proxy:9042
spring.cassandra.main.proxy=true
```

否则驱动从 gossip（`system.local` / `system.peers`）拿到的是集群内部节点地址，
应用侧不可达，会表现为反复重连、节点被标记 down。开启后，驱动发现的每个地址
都会被改写成这个入口。`proxy` 是静态声明，运行期不变；`proxy=true` 时接触点
必须恰好一个——一条 `hosts`，或 `service-name` 解析出的唯一端点（多代理实例请
收敛到一个 VIP/域名）。地址来自哪种来源是正交的，模式由用户显式声明，不做推断。

默认的 `DefaultDriver` 把 `HostSelectionPolicy` 设为
`TokenAwareHostPolicy(RoundRobinHostPolicy())`：带路由信息（分区键/token）的语句直发
持有该数据的副本，没有路由信息的语句与失败回退走 RoundRobin；自定义 `Driver` 可以替换
`HostSelectionPolicy`（见下文「自定义 driver」）。经普通 L4 代理时，节点由代理转发
选择，即使客户端按 token-aware 选中了节点，该节点的数据本地性也会丢失，正确性不受
影响。

**自定义 driver** — 把自己的 `Driver` 作为具名容器 bean 提供，并让条目指向它，替换
session 装配（例如设置自己的 `HostSelectionPolicy`，如换用 Scylla 分片感知驱动）。starter 始终注册
内置 `DefaultDriver`；`${driver}` 留空表示容器中唯一的 `Driver` bean，因此自己的 bean
与之并存后留空即启动歧义报错。给 bean 起名，并在每个要经它构建的条目上设置
`spring.cassandra.<name>.driver`：

```go
func init() {
    gs.Provide(func() StarterCassandra.Driver { return scyllaDriver{} }).Name("scylla")
}
```

```properties
spring.cassandra.main.driver=scylla
```
