# starter-iotdb 使用说明 — 参考手册

本文是详细使用说明，概览见 [README_CN.md](README_CN.md)。IoTDB 的数据模型、SQL 和
Go 原生客户端 API 属于 Apache IoTDB 的官方文档；本文只说明 Go-Spring 新增的部分。
以下行为由模块的 `starter.go`、`config.go`、`driver.go`、`client.go`、`session.go`、
`table.go`、`tree.go`、`health.go` 和 `run.go` 实现，并由可运行的
[examples/basic/](examples/basic/)、[examples/governance/](examples/governance/)、
[examples/observability/](examples/observability/)、[examples/load/](examples/load/)、
[examples/driver/](examples/driver/) 和 [examples/discovery/](examples/discovery/)
验证。

**激活方式**：任意 `spring.iotdb` 键都会激活模块（`OnProperty("spring.iotdb")`）。
前缀即实现名，每个 `spring.iotdb.<name>` 条目由 `conf.BindEach` 直接绑定，没有
`backend` 判别字段。每个条目创建一个名为 `<name>` 的 `*StarterIoTDB.Client` bean；
`health` 为 true 时再创建一个名为 `iotdb:<name>` 的健康指示器。

---

## 1. 完整示例工程

example 在同一个 IoTDB 2.0.10 服务上使用三个实例：不配置数据库的 `admin` 表模型实例
（用于创建表数据库）、指向该数据库的 `table` 实例，以及 `tree` 实例。admin 条目设置
`spring.iotdb.admin.pool.max-active=1`，用空 database 的连接池验证注释形式的 `USE`
会被拒绝且不会改变被复用的会话。文件树：

```
demo/
├── go.mod
├── main.go
├── service.go
├── conf/
│   └── app.properties
└── （可选）docker-compose.yml
```

**go.mod**（关键依赖）：

```
require (
    github.com/apache/iotdb-client-go/v2 v2.0.10
    go-spring.org/spring                v1.3.x
    go-spring.org/starter-iotdb         latest
    go-spring.org/starter-actuator      latest   // 可选：就绪检查 + /metrics
    go-spring.org/starter-otel          latest   // 可选：真实 trace/metric 导出
)
```

**main.go**：

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-iotdb"
)

func main() { gs.Run() }
```

**service.go** — 注入三个命名客户端：

```go
package service

import (
    "context"

    "github.com/apache/iotdb-client-go/v2/client"
    "go-spring.org/starter-iotdb"
)

type Service struct {
    Admin *StarterIoTDB.Client `autowire:"admin"`
    Table *StarterIoTDB.Client `autowire:"table"`
    Tree  *StarterIoTDB.Client `autowire:"tree"`
}

func (s *Service) Run(ctx context.Context) error {
    if err := s.Admin.Exec(ctx, "CREATE DATABASE IF NOT EXISTS iotdb_smoke_table"); err != nil {
        return err
    }
    if err := s.Table.Exec(ctx,
        "CREATE TABLE IF NOT EXISTS readings (device STRING TAG, temperature DOUBLE FIELD)"); err != nil {
        return err
    }
    if err := s.Tree.Exec(ctx, "CREATE DATABASE root.iotdb_smoke"); err != nil {
        return err
    }
    if err := s.Tree.Exec(ctx,
        "CREATE TIMESERIES root.iotdb_smoke.d1.temperature WITH DATATYPE=DOUBLE, ENCODING=PLAIN"); err != nil {
        return err
    }

    tablet, err := client.NewRelationalTablet("readings", []*client.MeasurementSchema{
        {Measurement: "device", DataType: client.STRING},
        {Measurement: "temperature", DataType: client.DOUBLE},
    }, []client.ColumnCategory{client.TAG, client.FIELD}, 1)
    if err != nil {
        return err
    }
    tablet.SetTimestamp(1_700_000_000_000, 0)
    tablet.SetValueAt("d1", 0, 0)
    tablet.SetValueAt(21.5, 1, 0)
    tablet.RowSize = 1
    if err := s.Table.Insert(ctx, tablet); err != nil {
        return err
    }
    return StarterIoTDB.HealthCheck(ctx, s.Table)
}
```

**conf/app.properties** — 上面用到的完整配置：

```properties
# admin 是不配置数据库的表模型客户端，负责创建表数据库。
# 它的单会话连接池用于注释 USE 拒绝回归。
spring.iotdb.admin.model=table
spring.iotdb.admin.host=127.0.0.1
spring.iotdb.admin.port=6667
spring.iotdb.admin.username=root
spring.iotdb.admin.password=root
spring.iotdb.admin.ping=true
spring.iotdb.admin.pool.max-active=1

spring.iotdb.table.model=table
spring.iotdb.table.host=127.0.0.1
spring.iotdb.table.port=6667
spring.iotdb.table.username=root
spring.iotdb.table.password=root
spring.iotdb.table.database=iotdb_smoke_table

spring.iotdb.tree.model=tree
spring.iotdb.tree.host=127.0.0.1
spring.iotdb.tree.port=6667
spring.iotdb.tree.username=root
spring.iotdb.tree.password=root
```

**验证**（使用仓库自带 example 和 Docker 中的 IoTDB 2.0.10）：

```bash
cd starter/starter-iotdb/examples/basic
docker compose -p gs-iotdb-example up -d
go run .
# 输出：IoTDB round trip OK: table=21.5 tree=22.5
docker compose -p gs-iotdb-example down -v
```

example 的 `check.sh` 用仓库的冒烟辅助函数执行同一流程，并在结束时清理容器。compose
服务设置 `dn_rpc_address=0.0.0.0`、限制 `MEMORY_SIZE`，并用 DataNode 自身的
“set up successfully” 日志行来判断就绪，因为 RPC 端口会早于服务就绪开放。
[examples/governance/](examples/governance/) 让同一个客户端针对前置本地 TCP 代理的
IoTDB，演练可热更新的超时、熔断与限流规则。

---

## 2. 装配与时序

### 2.1 Bean 生命周期

```
import starter-iotdb
  └─ starter.Component("iotdb", Kind("iotdb"), Claims("${spring.iotdb}", ""), Config[Config]())
  └─ gs.Provide(func() Driver { return DefaultDriver{} }).Name("DefaultDriver")
  └─ gs.Module(OnProperty("spring.iotdb"))
        └─ 从绑定视图隐藏 `spring.iotdb.default-driver`
        └─ conf.BindEach(p, "${spring.iotdb}", ...)
              ├─ Provide(newClient, name, Config, Driver, *outbound.Runtime).Name(<name>)
              │       .Destroy((*Client).Close)
              └─ Provide health.Indicator，名为 "iotdb:<name>"（health=false 时跳过）

gs.Run()
  ├─ newClient：由选中的 Driver 装配客户端
  │     └─ DefaultDriver：发现模式下先按 service-name 解析一次端点快照并作为
  │           node-urls 种子（mesh 模式忽略 service-name）→
  │           poolConfig（地址、凭据、TLS、fetch size、
  │           时区、重连次数、数据库）→
  │           TableSessionPool（model=table）或 SessionPool（model=tree）→
  │           NewTableClient / NewTreeClient：
  │           ExecutorFor("iotdb", "iotdb:<address>", nil, TimeoutRetry)
  │           外面套 GuardCall，最底层是 RawCall
  ├─ 仅 ping=true：构造期执行一次 HealthCheck（墙钟 ping-timeout），失败则销毁客户端
  └─ SIGTERM / 停机：Client.Close 释放调用链并关闭连接池（幂等，重复调用返回首次结果）
```

绑定校验分两层：字段的 `expr` 标签在绑定期约束单字段规则（`model` 只能是 `table` 或
`tree`，`fetch-size` 为正且不超过 int32 上限，`connect-retry-max`、`ping-timeout`、
`pool.connection-timeout`、`pool.wait-timeout` 为正，`port` 在 0..65535 内）；
`Config.Validate` 是 `conf.Validator` 钩子，检查跨字段规则（至少一种地址形式、`host` 与
`node-urls` 互斥、`host` 不带端口且配了 `host` 时 `port` 为 1..65535、`node-urls` 条目
格式与端口范围、凭据成对、`pool.max-active` 为正）。手工构造 `Config` 交给
`DefaultDriver` 或自定义 `Driver` 不会自动再校验，调用方需自行调用 `Config.Validate()`，
并自行保证 `expr` 标签里的单字段约束（例如交给 `DefaultDriver` 的未知 `model` 不会报错，
而是按 `table` 处理）。
创建会话池不会建立连接，第一次获取会话时才连接。

`newClient` 没有 `Init` 阶段：Driver 返回完整的 `*Client`（身份、执行器和调用链），
`Client.Close` 是唯一的销毁点，且幂等：首次调用释放调用链并关闭连接池，重复调用（含并发）
返回首次结果，不会再次关闭连接池。启动探针失败时也会销毁刚创建的客户端，不会遗留连接池。

### 2.2 会话与调用生命周期

每次 `Insert`、`Exec`、`Query` 都从模型对应的原生连接池借一个会话，并在本次尝试结束时
归还：

- **表模型**：`TableSessionPool.GetSession` 返回 `client.ITableSession`；调用它的
  `Close` 会把会话还给连接池。查询的结果集会占用该会话，直到结果集关闭。
- **树模型**：`SessionPool.GetSession` 返回 `client.Session`；归还要调用
  `SessionPool.PutBack`。对树模型调用 `Session.Close` 会关闭连接，starter 的正常路径
  不会这样做。

调用依次经过 `GuardCall`（在 operation 上声明 service）→ resilience 执行器 →
`RawCall` → 会话。执行器看到整次调用（含重试）。每次重试都会重新借一个会话。服务端
的判定错误（`*client.ExecutionError`、`*client.BatchError`）在结算本轮前标记为
服务端答复，不作为熔断或摘除端点的证据；调用方仍会拿到该服务端错误。传输失败按执行器
的重试策略处理。

`Query` 先在执行器内执行查询，再在会话仍被占用时把 `*Rows` 交给回调。每次
`Rows.Next(ctx)` 都是独立的受治理 `fetch` 调用（不重试，与开启查询共享超时、熔断、限流
和可观测性）；类型读取方法从内嵌的 `*client.SessionDataSet` 提升而来，不发 RPC；
`Rows.Close` 不受治理，保证清理不会被打开的熔断器挡住；内嵌的 `SessionDataSet` 字段是
raw 逃生口，对它调用 `Next`/`Close` 会绕过治理。starter 在回调返回后（包括 panic 路径）关闭结果集并归还会话。
不要在回调返回后保留 `Rows`，也不要把它交给其他 goroutine。

客户端库的 `SessionDataSet.Next` 使用查询执行时捕获的 `timeoutMs`，且不响应单次 fetch
的 context；因此 `Rows.Next` 的治理超时只能在访问日志里归类超时，不能中断已经在途的拉取。

健康检查是例外：`HealthCheck` 直接从连接池取会话，不进入治理链。就绪探针必须反映
后端，而不是限流器或已断开的熔断器，也不能计入操作指标或熔断统计。探针的
`ping-timeout` 由 starter 自己按墙钟强制（§3.3），底层原生调用不感知 context。

context 处理有三个来自客户端库的限制：

1. `Insert` 和 `Exec` 不接受 context。starter 在开始前检查 context，然后调用客户端库；
   已经在途的原生调用不会被取消。
2. `Query` 把 context 截止时间换算成客户端库查询方法接受的毫秒超时，该值只随请求发给
   服务端限时，客户端读没有 deadline。树模型的 `Ping` 直接接收 context，但上游 thrift
   不消费 context deadline、客户端也没有设 socket 超时（SocketTimeout 为 0），因此截止
   时间不生效；表模型的 `SHOW DATABASES` 同样只有服务端超时。
3. 等待空闲会话受 `pool.wait-timeout` 约束；单机会话的 `pool.connection-timeout` 只覆盖
   传输拨号与 TLS 握手，不覆盖其后的 `OpenSession`——`OpenSession` 卡住时获取会话会
   一直阻塞（`pool.wait-timeout` 只限制等待空闲会话）。集群 `node-urls`（以及 discovery
   种子）路径使用客户端库自己的连接行为，连接超时为 0，拨号和会话建立都没有客户端超时。
   共享治理块里的 `connect-timeout` 是给拨号路径读取本轮 context 的客户端用的；本
   starter 的原生拨号不消费它。

### 2.3 模型选择与 API 范围

`model` 在构建连接池时固定。实例的 `model` 决定 SQL 方言、会话类型和 Tablet 类型；
切换模型需要换一个配置条目。

公共客户端 API：

| 方法 | 表模型 | 树模型 |
|---|---|---|
| `Insert(ctx, tablet)` | `ITableSession.Insert`，Tablet 用 `client.NewRelationalTablet` 构造 | `Session.InsertTablet(tablet, false)`，Tablet 用 `client.NewTablet` 构造；由客户端库排序 |
| `Exec(ctx, sql)` | 表 SQL，例如 `CREATE TABLE`；查询用 `Query` | 树 SQL，例如 `CREATE TIMESERIES` |
| `Query(ctx, sql, fn)` | `*Rows` 交给 `fn`；`Rows.Next(ctx)` 受治理，内嵌的 `*client.SessionDataSet` 提升类型读取；starter 负责关闭 | 相同 |
| `HealthCheck(ctx, client)` | 一条只读 `SHOW DATABASES` 查询（starter 墙钟按 `ping-timeout` 返回） | 会话自身的 `Ping`（starter 墙钟按 `ping-timeout` 返回，context 在上游 thrift 不生效） |
| `Close()` | 释放执行器并关闭表模型连接池；幂等，重复调用返回首次结果 | 释放执行器并关闭树模型连接池；幂等，重复调用返回首次结果 |

树模型专用的 `InsertRecord`、`InsertRecords`、`InsertAlignedTablet`、`DeleteData`
和时区设置等方法不在公共 API 内；仍可通过 `Exec`、`Query` 执行 SQL。树模型查询结果
包含客户端添加的 `Time` 列，服务端的测点名是完整路径；请用 `rows.GetColumnNames()` 返回
的名字（或按下标读取的方法）读取，不要只写测点名。example 的 `resultColumn` 辅助函数
同时接受完整列名和测名后缀。

`Exec` 和 `Query` 会在任意语句边界拒绝会话级 `USE`，包括被 SQL 注释（行首的
`/* ... */` 或 `--` 行注释）屏蔽后或分号后的语句；注释、字符串字面量和带引号标识符
里的词不算语句。Client 只为一个操作借用会话并立即归还，会话级 `USE` 要么对下一次调用
无效，要么泄漏给其他借用者。请在实例上设置 `database`。表模型连接池在会话归还时会
恢复配置的数据库；树模型连接池没有这个重置，所以树模型条目通常留空 `database` 并
使用完整路径。

自定义 `Driver` 可以自行构建连接池并调用 `NewTableClient` 或 `NewTreeClient`，由条目的
`driver` 键选中，未设置时继承家族级的 `spring.iotdb.default-driver`。内置的 `DefaultDriver`
始终注册，因此应用一旦贡献其他 `Driver` bean，空的选中键就是歧义错误——在条目上写
`driver`（或统一设置 `default-driver`）来指定 bean。手工构造的 `Config` 交给
`DefaultDriver` 或自定义 `Driver` 时不会自动再校验，需要时由调用方自己调用
`Config.Validate()`。`Client.SetCallWrapper` 可以在调用链上安装自定义层（仅构建期调用）。

### 2.4 服务标签与服务发现

治理服务标签在设置了 `service-name` 时是 `iotdb:<service-name>`，否则是
`iotdb:<address>`，其中 `<address>` 是第一个 `node-urls` 条目或 `host:port`。
限流和熔断状态按实例标签隔离：指向同一地址的两个条目共享一个桶；多节点条目是一个
客户端，按第一个节点或服务名命名。

设置 `service-name`（且非 mesh 模式）时，Driver 在构造期解析一次端点快照，按 Endpoint
资格分层排序后作为原生会话池 `node-urls` 的种子：先取非 disabled、健康且 `Weight != 0`
的端点，再取其它健康端点；若没有任何健康端点，则降级为先取非 disabled 且 `Weight != 0`
的端点，再取其余非 disabled 端点（后端不追踪健康时 `Healthy` 恒为 false，自然走降级
顺序）。配置的 `host`/`node-urls` 会被忽略并打印警告。后续端点选择由客户端库负责，所以
重新发布地址不会重新刷新已运行的连接池。mesh 模式下忽略服务名，直连固定地址。未设置
`service-name` 时，`node-urls` 直接交给客户端库。discovery 种子走集群路径，连接超时为 0
（见 §2.2）。

---

## 3. 配置参考

所有键都在 `spring.iotdb.<name>.` 下。每个条目都是一个实例，没有家族级默认桶。
`model` 和地址决定条目是什么；校验在绑定时执行。

### 3.1 实例、探针与治理基线键

| 键 | 类型 | 默认值 | 行为 / 交互 | 配置错误后果 |
|---|---|---|---|---|
| `driver` | string | `""` | 指定装配该客户端的 `Driver` bean。空值回退到 `spring.iotdb.default-driver`；后者也为空时使用容器中唯一的 `Driver` bean。 | 应用贡献 Driver 后留空 → bean 歧义错误；名字不存在 → 启动错误。 |
| `spring.iotdb.default-driver` | string | `""` | 条目旁的家族级键（实例不能命名为 `default-driver`）：所有未设置 `driver` 的条目都通过它指定的 Driver bean 装配。在组织基线里设置一次即可，不用逐条目写。 | 拼写错误 → 首个继承它的条目启动失败。 |
| `model` | string | `table` | `table` 或 `tree`；决定原生连接池、SQL 方言、会话类型和 Tablet 类型。 | 其他值 → 绑定校验错误。 |
| `host` | string | `""` | 单机 RPC host。与 `port` 一起设置，或改设 `node-urls`，不能同时设置；`host` 内不能带端口。设置 `service-name` 时会被忽略并打印警告。 | 所有地址形式都没有、同时设置两种固定形式、或把 `host:port` 写进 `host` → 绑定错误。 |
| `port` | int | `6667` | 单机 RPC 端口，设置 `host` 时范围 1..65535；设置 `node-urls` 时忽略。 | 非数字/超出范围 → 绑定错误；仅在忽略时允许 `0`。 |
| `node-urls` | array | `—` | 集群/双活 RPC 端点（`host:port`，支持带方括号的 IPv6）。端口必须是 1..65535 的数字。设置 `service-name` 时会被忽略并打印警告。 | 条目格式错误、缺少 host/port、端口非数字或越界，或与 `host` 同时设置 → 绑定错误。 |
| `service-name` | string | `""` | 经由服务发现寻址：Driver 在构造期解析一次端点快照，按 Endpoint 资格分层排序（优先非 disabled、健康且 `Weight != 0`，其次其它健康端点；无健康端点时先列未 drain 再列其余非 disabled）后作为原生连接池的种子。空值表示直接寻址。mesh 模式忽略它并直连固定地址。 | 设置后未 cite `discovery` 后端，或服务名无法解析/无端点 → 启动错误。 |
| `discovery` | string | `""` | 解析 `service-name` 的发现后端 bean 名；没有家族级回退。 | 指向不存在的 bean → 启动错误。 |
| `scheme` | string | `""` | 把发现结果收窄到指定传输方案的端点（如 `tls`）。空值返回全部方案；仅在设置 `service-name` 时生效。 | 无匹配端点 → 启动错误。 |
| `username` / `password` | string | `""` | 两者都设置才认证；都空表示匿名访问。 | 只设置一侧 → 绑定错误。 |
| `database` | string | `""` | 初始数据库。表模型用它选择表数据库；树模型通常留空。 | 表数据库不存在 → 获取会话失败。 |
| `fetch-size` | int | `1024` | 每次往返获取的行数。 | 非正数或超过 int32 → 绑定错误。 |
| `time-zone` | string | `Asia/Shanghai` | 会话时区；应用不能依赖主机时区时设为 `UTC`。 | 服务端不接受的名字会在获取会话时暴露。 |
| `connect-retry-max` | int | `3` | 客户端库内部的重连次数。 | 非正数 → 绑定错误。 |
| `ping` | bool | `false` | 构造期执行一次 `HealthCheck`，探针返回错误时让启动失败。默认关闭，使尚未就绪的服务不阻塞启动。探活由 starter 按 `ping-timeout` 墙钟限定，到期返回超时（见 `ping-timeout`）。 | 服务未启动时 `ping=true` → 启动错误；服务端不响应 → 启动在 `ping-timeout` 后报超时。表模型实例若设置了 `database`，该数据库在探针时也必须已存在。 |
| `ping-timeout` | duration | `1500ms` | starter 自己实现探活（`HealthCheck`，启动 ping 与健康指示器共用）的墙钟上限：后台执行取会话与原生 ping/查询，到期即返回超时错误，不依赖驱动是否遵守 context。超时后底层原生调用仍会继续并占着借出的会话，直到驱动返回（树模型 Ping 无 socket 超时，可能一直卡到连接断开）。 | 非正数 → 绑定错误；到期返回 `iotdb: health check timed out after <值>`。 |
| `health` | bool | `true` | 为 actuator 贡献名为 `iotdb:<name>` 的 `health.Indicator`。 | `health=false` → `/readyz` 中没有 `iotdb:<name>` 组件。 |
| `retry-writes` | bool | `false` | 取消 `Insert` 和 `Exec` 的不重试保护；默认关闭，因为治理重试会以新请求重跑调用。 | `Insert`/`Exec` 仍受超时/熔断/限流保护，只是不重试。 |
| `timeout` | duration | `0` | 一次受治理调用的总时间预算（含重试和退避）。查询会把它换算成客户端库的毫秒超时放进请求（只有服务端限时）；插入、非查询与树 Ping 等原生调用无法在途取消，治理超时只能归类超时，不能中断在途调用。 | 0 采用保守下限 3s；太小 → 慢调用按本轮截止时间失败。 |
| `connect-timeout` | duration | `0` | 给拨号路径读取本轮 context 的客户端使用的连接预算。IoTDB 原生连接池不消费它，其连接预算由 `pool.connection-timeout` 负责。 | 0 采用保守下限 1s；不影响原生连接池自己的连接预算。 |

### 3.2 连接池与 TLS 键

| 键 | 类型 | 默认值 | 行为 / 交互 | 配置错误后果 |
|---|---|---|---|---|
| `pool.max-active` | int | `10` | 原生连接池的最大会话数（`connpool.Settings.MaxActive`）。 | 非正数 → 绑定错误。 |
| `pool.max-idle` | int | `5` | 共享连接池块键，为共享基线保留；原生会话池没有空闲栈，忽略该键。 | — |
| `pool.max-lifetime` | duration | `2m` | 共享连接池块键，为共享基线保留；原生会话池没有生命周期旋钮，忽略该键。 | — |
| `pool.connection-timeout` | duration | `5s` | 单机会话的传输连接预算（拨号 + TLS 握手）；不覆盖连接后的 `OpenSession`（`OpenSession` 卡住时获取会话会一直阻塞）。集群 `node-urls`（含 discovery 种子）路径不接收该预算，连接超时为 0。 | 非正数 → 绑定错误；太小 → 慢网络下获取会话失败。 |
| `pool.wait-timeout` | duration | `5s` | 连接池耗尽时，操作等待空闲会话的最长时间；不限制建立新会话时的 `OpenSession`。 | 非正数 → 绑定错误；太小 → 负载下出现 `get session timeout`。 |
| `pool.compression` | bool | `false` | 该连接池会话的 RPC 压缩。 | — |
| `tls.enabled` | bool | `false` | 通过共享 `security.TLSConfig` 块启用客户端 TLS。 | TLS 文件加载失败 → 启动错误。 |
| `tls.cert-file` / `tls.key-file` | string | 空 | 双向 TLS 的客户端证书/私钥；两者一起设置。 | 只设置一侧 → 启动时 TLS 构建错误。 |
| `tls.ca-file` | string | 空 | 校验服务端用的 PEM CA 包。 | 文件缺失或不可读 → 启动错误。 |
| `tls.server-name` | string | 空 | 校验证书时使用的名称。 | 证书与名称不匹配 → 校验失败。 |
| `tls.insecure-skip-verify` | bool | `false` | 跳过对端校验，仅用于本地测试。 | 生产环境会失去服务端身份校验。 |

### 3.3 健康检查实现

健康检查是 `HealthCheck`：直接从原生连接池借一个会话，绕过治理链。starter 自己按
`ping-timeout`（未配置则用 1500ms 默认值）在墙钟上限定探活：取会话与 ping/查询放到后台
goroutine，到期即返回超时错误（`iotdb: health check timed out after <值>`），不依赖底层
驱动是否遵守 context。

- **表模型**：通过借用的会话执行 `SHOW DATABASES`；context 截止只被换算成放进请求的毫秒
  超时，由服务端限时，客户端读没有 deadline。
- **树模型**：调用会话的 `Ping(ctx)`；上游 thrift 调用不检查 context deadline，客户端
  也没有设 socket 超时，因此 context 本身不构成实际截止，靠 starter 的墙钟兜底。

超时返回后，底层原生调用仍会继续并占着借出的会话，直到驱动返回（树模型 Ping 可能一直
卡到连接断开）。获取会话本身同样不在驱动侧受 context 控制：等待空闲会话受
`pool.wait-timeout` 约束，单机拨号与 TLS 握手受 `pool.connection-timeout` 约束，但
`OpenSession` 不受该预算约束；集群 `node-urls`（含 discovery 种子）路径连接超时为 0。
这些底层调用都不再阻塞探针返回，但会被后台探活保留到驱动返回为止。

### 3.4 重试键

内嵌的 `resilience.TimeoutRetry` 是该实例交给治理执行器的静态基线；通过治理源下发的
规则优先。`timeout` 和 `connect-timeout` 两条在 §3.1 中说明，下面是重试部分。timeout 或
connect-timeout 为 0 时采用家族的保守下限（3s / 1s）；重试计划为 0 表示不重试。

| 键 | 类型 | 默认值 | 行为 / 交互 |
|---|---|---|---|
| `retry.max-retries` | int | `0` | 首次失败后的额外尝试次数。 |
| `retry.initial-interval` | duration | `0` | 第一次重试前的退避。 |
| `retry.multiplier` | float | `0` | 重试间隔的指数增长因子。 |
| `retry.max-interval` | duration | `0` | 增长后间隔的上限。 |
| `retry.randomization-factor` | float | `0` | [0,1) 的抖动比例。 |
| `retry.retry-budget` | int | `0` | 执行器同时进行的重试次数上限。 |

重试只作用于传输异常（`thrift.TTransportException`）；服务端判定错误（`*client.ExecutionError`
或 `*client.BatchError`）是服务端答复，不重试。重试会在每次尝试重新借会话。`Insert` 和
`Exec` 是写操作，除非 `retry-writes=true`，否则标记为不重试；`Rows.Next` 永不重试，因为
失败的拉取会让结果集处于不确定状态。启用 `retry-writes` 前请确认重复写入 Tablet 是幂等的。

### 3.5 可观测性

没有可观测性配置键：客户端构建时插桩总是生效。真实 span/指标需要导入 `starter-otel`；
否则这些信号为空操作，只有访问日志会写出。声明字段是 `db.system=iotdb` 和操作词；SQL
只作为 span/日志明细，不作为指标标签。

starter 不注册 `connpool` 指标：两种原生会话池都不提供统计数据。

---

## 4. 验证与故障演练

### 4.1 真实后端冒烟

```bash
cd starter/starter-iotdb/examples/basic
./check.sh
```

脚本启动 `apache/iotdb:2.0.10-standalone`，等待 DataNode 自身打印就绪日志，运行 example
并查找 `IoTDB round trip OK:`。没有 Docker 时以警告跳过；退出时清理容器。手动重复运行
前先执行 `docker compose -p gs-iotdb-example down -v`；example 的树模型初始化使用
`CREATE DATABASE`，因为 2.0.10 的树模型解析器这里不接受 `IF NOT EXISTS`。
治理演练在 [examples/governance/](examples/governance/)，运行方式相同（`./check.sh`）。

### 4.2 通过 actuator 看健康

导入 `starter-actuator`（可选再导入 `starter-otel`）并配置其地址，然后访问：

```bash
curl -s :9370/readyz | jq .        # 组件包含 iotdb:table、iotdb:tree
```

停止 IoTDB 服务会让表模型的 `SHOW DATABASES` 或树模型的 `Ping` 失败；恢复服务后指示器
恢复。探针有意位于治理链之外。服务端接受连接后不响应时，探针在 `ping-timeout` 后返回
超时（starter 墙钟）；底层原生调用仍会在后台运行并占着借出的会话，直到驱动返回。

### 4.3 观察受治理的调用

```bash
grep _app_iotdb_access app.log | tail -3
# db.system=iotdb db.operation=exec db.statement="CREATE TABLE ..." status=ok duration_ms=...
curl -s :9370/metrics | grep -E 'db.client.(operation.duration|attempt.duration|active_requests)'
```

`Insert` 的 `db.operation=insert`，且没有 `db.statement`；客户端库的公开 Tablet API 不
暴露目标表名。每次 `Rows.Next` 是一个受治理的 `db.operation=fetch` 调用，因此页拉取的
耗时和失败会与开启 `query` 一起可见；提升出来的类型读取是本地操作，不产生信号。

### 4.4 启动探针演练

给实例设置 `ping=true` 并停止服务端，然后启动应用。构造期的 `HealthCheck` 失败，启动
中止并返回 `failed to reach iotdb at <address>`，刚创建的客户端会被销毁。表模型实例若
同时设置了 `database`，该数据库必须在探针执行前已经存在。若服务端不响应而不是拒绝连接，
`HealthCheck` 在 `ping-timeout` 后返回超时并中止启动（starter 墙钟），底层原生调用在后台
继续到驱动返回。

### 4.5 context 与超时演练

给 `Query` 一个很短截止时间的 context。截止时间会换算成毫秒查询超时并随查询请求发送，
只有服务端按它限时，客户端读没有 deadline。`Insert` 和 `Exec` 只在调用前检查 context；
服务端回复很慢时，由于这两个客户端库方法不接受 context，请求仍会运行到原生超时。树模型
`Ping` 收到的 context 在上游 thrift 不生效（无 socket 超时）；`OpenSession` 不受
`pool.connection-timeout` 约束，集群路径连接超时为 0。连接池耗尽由 `pool.wait-timeout`
决定，不由调用方 context 决定。

---

## 5. 排障

| 现象 | 可能原因 | 处理 |
|---|---|---|
| 启动：`address is required` | `host`、`node-urls`、`service-name` 都没设置 | 设置 `host`/`port`、`node-urls` 或 `service-name`。 |
| 启动：`host/port and node-urls are mutually exclusive` | 同时设置了两种地址 | 只保留一种。 |
| 启动：`host ... must not include a port` | `host=127.0.0.1:6667` | 把端口放到 `port`。 |
| 启动：`invalid node-urls entry` | 缺少 host/port，或端口不是 1..65535 的数字 | 修正 `host:port` 条目；IPv6 地址加方括号。 |
| 启动：发现后端或服务找不到 | 设置了 `service-name` 但没有有效的 `discovery` bean，或服务没有解析出端点 | 引用存在的发现 bean；检查服务名和后端快照。 |
| 启动：`model` 绑定校验失败 | `model` 拼写错误；绑定期由字段的 `expr` 标签拒绝 | 使用 `table` 或 `tree`。 |
| 启动：TLS 构建错误 | CA/证书/私钥缺失或不可读；证书和私钥只设置了一侧 | 修复文件；双向 TLS 同时设置证书和私钥。 |
| 启动后获取会话失败 | 表模型 `database` 不存在、凭据错误或服务端未启动 | 先创建表数据库（可另配一个不带 `database` 的 admin 条目）；检查凭据和地址。 |
| `USE is not supported` | 应用通过 `Exec` 或 `Query` 执行了 `USE` 语句 | 在实例上设置 `database`；树模型用完整路径。 |
| 树模型查询：`unknown column name: temperature` | 树模型结果列名是完整测点路径，客户端还会加 `Time` 列 | 从 `rows.GetColumnNames()` 取名字、匹配路径后缀，或使用按下标读取的方法。 |
| 查询没有在 context 截止时间停止 | 截止时间被换算为请求里的毫秒查询超时（仅服务端限时，客户端读无 deadline），慢原生调用仍可能超过它；树模型 `Ping` 的 context 在上游 thrift 也不生效 | 约束服务端工作和连接池超时；见 §2.2。 |
| 启动或就绪探针超时 | 服务端接受连接后不响应；starter 在 `ping-timeout` 墙钟到期后返回超时，底层驱动调用仍会在后台继续（树模型 Ping 无 socket 超时，可能卡到连接断开） | 检查服务端与网络状态；`ping-timeout` 已能保证探针返回，调大只影响等待时间。 |
| `get session timeout` | `pool.max-active` 个会话被占满 | 调大 `pool.max-active`，调整 `pool.wait-timeout`，并及时归还会话；查询回调返回前一直占用会话。 |
| 没有 span 或指标 | 未导入 `starter-otel` | 导入 `starter-otel` 并配置 provider。 |
| 没有 `connpool.*` 指标 | 原生会话池不提供统计数据 | 属预期；使用服务端信号和操作信号。 |
| 服务端已启动但表模型启动探针失败 | `database` 指向尚未创建的数据库 | 启动前创建该数据库，或在引导条目上不设置 `database`。 |
| 重复运行 example 时 `CREATE DATABASE root...` 失败 | 2.0.10 树模型解析器这里不接受 `IF NOT EXISTS` | 用 `docker compose -p gs-iotdb-example down -v` 重置（冒烟脚本会做），或换一个新的树数据库名。 |

---

## 6. 设计健康度

| 项 | 值 |
|---|---|
| 必填输入 | 一种地址形式（`host`+`port`、`node-urls` 或 `service-name`）；凭据成对；表模型的 `database` 在首次获取会话时必须存在 |
| 外部依赖 | `github.com/apache/iotdb-client-go/v2` v2.0.10，Apache-2.0；已用 IoTDB 2.0.10 验证 |
| 模型接口 | 表模型 `TableSessionPool` / `ITableSession`；树模型 `SessionPool` / `Session` |
| 有意保留的缺口 | 树模型专用快捷方法、连接池统计、插入/非查询与树 Ping 等原生调用的在途取消、集群路径的客户端超时、服务发现重新发布后的在线重解析 |
| 已知陷阱 | 对池化会话使用 `USE`；树模型结果列名；表模型健康检查用元数据查询（表会话没有 `Ping`）；树模型 `Session.Close` 关闭连接而不是归还；`ping-timeout` 由 starter 墙钟强制、超时后底层调用仍可能带着借出的会话卡着；`OpenSession` 不受 `pool.connection-timeout` 约束 |

原生连接池的等待超时只约束等待空闲会话；单机连接预算只覆盖拨号和 TLS 握手，
`OpenSession` 不受其约束；集群路径连接超时为 0。调用方 context 通过查询请求里的服务端
超时限制查询，但不会中断在途原生调用；树模型 `Ping` 收到的 context 在上游 thrift 不
生效，探活的截止由 starter 自己按墙钟实现。这些限制来自客户端库两套会话接口的本身能力，
不是 starter 的选择。
