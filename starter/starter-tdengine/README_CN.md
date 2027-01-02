# starter-tdengine

[English](README.md) | [中文](README_CN.md)

`starter-tdengine` 为 Go-Spring 提供 TDengine 支持，基于官方
[driver-go](https://github.com/taosdata/driver-go) v3 的 **websocket 驱动**
（taosWS）—— 纯 Go、无需安装客户端库、无 CGO。bean 是一个 `*sql.DB`
连接池：多实例客户端、可选 fail-fast 启动探活、连接缝上的逐语句可观测与韧性，
以及每实例健康指示器。

## 安装

```bash
go get go-spring.org/starter-tdengine
```

## 快速开始

### 1. 导入

```go
import _ "go-spring.org/starter-tdengine"
```

### 2. 配置

```properties
spring.tdengine.a.dsn=root:taosdata@ws(127.0.0.1:6041)/power
spring.tdengine.a.pool.max-active=8
```

前缀即实现名：每个 `spring.tdengine.<name>` 条目都是一个实例，没有 `backend` 判别字段。

### 3. 注入

```go
type Service struct {
    Client *StarterTDengine.Client `autowire:"a"`
}
```

### 4. 使用

```go
_, err := s.Client.ExecContext(ctx,
    "INSERT INTO power.d001 USING power.meters TAGS('beijing') VALUES (NOW, 10.5)")
rows, err := s.Client.QueryContext(ctx, "SELECT COUNT(*) FROM power.meters")
```

包装类型内嵌裸 `*sql.DB`，整个 `database/sql` 方法集——
`Query/Exec/BeginTx/PingContext` 等——按原样提升。

## 核心特性

- **多实例客户端** — 每个 `spring.tdengine.<name>` 条目都是独立 bean，拥有各自的配置。
- **fail-fast 启动探活 + 健康指示器** — 启动期一次 `PingContext`（需 `ping=true`；
  默认关闭，使尚未就绪的 server 不阻塞启动），`tdengine:<name>` 指示器供
  `starter-actuator` 聚合（`health=false` 可跳过）。
- **逐语句韧性 + 可观测** — 语句经守卫过的 driver.Conn 流动：每条语句外套
  限流、熔断与故障注入（预处理语句的参数绑定路径同样覆盖），并声明其语义身份，
  交由 resilience 层发射（见[可观测](#可观测)）。带错误的服务端答复归咎于请求
  而非端点：它永远不会触发熔断。
- **连接池指标** — 与所有带池 starter 共用的 `pool` 配置块，水位上报给运行时的
  池观察者。
- **websocket 线路、零 CGO** — 支持任何运行 taosAdapter 的 TDengine
  ≥ 3.3.6；TLS 由 `wss://` DSN 或 `tls` 块开启。

## 高级特性

**多客户端** — 配置更多条目并按名注入：

```properties
spring.tdengine.hot.dsn=root:taosdata@ws(10.0.0.1:6041)/power
spring.tdengine.cold.dsn=root:taosdata@ws(10.0.0.2:6041)/archive
```

**自定义 driver** — 提供自己的 `Driver` bean 来替换客户端装配（例如锁定其它
线路协议或连接调优）。starter 无条件注册内置的 `DefaultDriver`；你的 bean 与它并存，
不覆盖任何东西。给它命名，`${driver}` 键指向它的每个条目都经它装配。`driver` 留空表示
容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；你的 bean 存在之后留空
即启动报错，因此每个要用它的实例都要写 `spring.tdengine.<name>.driver`。模块注册实现，
配置决定用哪一个。在包 init 里注册（构造函数返回 `StarterTDengine.Driver`）：

```go
func init() {
    gs.Provide(func() StarterTDengine.Driver {
        return restDriver{}
    }).Name("rest")
}
```

```properties
spring.tdengine.hot.driver=rest
```

## 可观测

`driver-go` 自身不带埋点。starter 因此只**声明**每条语句是什么
（`driver.go`）：语句种类（`exec`/`query`/`prepare`）、`db.system`/`db.operation`
标签，以及作为 `db.statement` span/日志 detail 的 SQL（截断至 512 字节）。
信号本身由 **resilience 层发射**——它是 executor 链条上唯一看得见整次调用
（含重试）的点。除 call 级 `db.client.operation.duration` 直方图外，每次
调用还多一条 attempt 级的 `db.client.attempt.duration` 直方图，以及 tag 为
`_app_tdengine_access` 的访问日志。未引入 `starter-otel` 时全部为 no-op。

## 设计说明

* **DSN 刻意保持整体。** `dsn` 是驱动的统一格式（`user:pass@ws(host:port)/db`），不拆成
  host/port/user 字段，因此驱动自身的参数面（`?readTimeout=…`）原样透传。
* **TDengine 没有事务。** 提升上来的 `Begin`/`BeginTx` 委托给驱动，由它报错——不要基于
  `database/sql` 事务来构建。
* **守卫落在 driver 连接层。** 限流、熔断与故障注入包裹每条池化连接上的每次
  `ExecContext`/`QueryContext`，因此所有调用方——包括架在池上的 ORM——都被覆盖，无需记得用
  `Guarded*` 助手。`PrepareContext` 本身是一次网络往返，同样作为一轮受守卫；它返回的
  语句每次执行也都受守卫——参数绑定路径是时序场景的高吞吐主路径，不能是未治理的那一条。
  这条路径有一个限制：taosWS 的语句类型只实现了无 ctx 的 `Exec`/`Query` 一对
  （没有 `driver.StmtExecContext` / `driver.StmtQueryContext`），`database/sql` 因此回退到
  它们，调用方的 ctx 到不了驱动；轮上的超时到不了网络层。限流、熔断、故障注入层和所有
  发射的信号仍然生效，网络交换由驱动 DSN 的 `readTimeout` / `writeTimeout` 兜底。
* **服务端错误是答复，不是故障。** 带服务端错误码的错误（`*taoserrors.TaosError`）是服务端
  对这条语句的裁决——语法错误、表不存在——在轮结算前就被标记为答复，因此既不计失败连击，
  也不作为熔断证据。驱动本地产生的错误（unknown/invalid-connection 码）仍按故障处理。不做
  更细的划分：驱动不发布错误码表；同样原因也不声明重试类。
* **并非 `database/sql` 能表达的一切都可用。** 超级表/无模式写入仍是原生 SQL。DSN 指向
  taosAdapter 端点（可多个），端点间的故障转移由驱动自己负责，因此 starter 层不做寻址：
  没有 `service-name`，也没有 gs 的负载均衡。taosWS 会忽略请求 ctx：拨号（`Connect`）、
  `Ping` 以及每次 `ExecContext` / `QueryContext` / `PrepareContext` 都只从 ctx 里取请求 ID，
  从不等待 ctx 的截止时间，所以 `connect-timeout` 和治理的 `timeout` 规则都无法中断在途调用。
  网络交换由驱动 DSN 的 `readTimeout` / `writeTimeout` 以及 websocket 拨号器 45s 握手超时
  限定；`ping` 探活由 starter 自己按 `ping-timeout` 墙钟限定（`HealthCheck` 到期直接返回，
  底层驱动调用要到自身 socket 超时才结束）。`tls` 块只映射驱动能表达的
  两项：`tls.enabled` 强制端点走 `wss`、`tls.insecure-skip-verify` 映射驱动的 `skipVerify`；
  驱动没有证书钩子（`tls.ca-file`/`cert-file`/`key-file`/`server-name` 绑定期拒绝）。不配
  `tls` 时 `wss://` DSN 与 `skipVerify` 参数照旧。
* **服务端版本有要求。** driver-go v3.8.2 在 websocket 路径上需要 TDengine ≥ 3.3.6.0；
  更老的服务端会在启动探活（`ping=true`）时报驱动的版本错误，否则在首次使用时暴露。
