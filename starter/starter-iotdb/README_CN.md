# starter-iotdb

[English](README.md) | [中文](README_CN.md)

`starter-iotdb` 基于官方 [iotdb-client-go](https://github.com/apache/iotdb-client-go)
v2 客户端把 Apache IoTDB 接入 Go-Spring。一个配置族、一个可注入的
`*StarterIoTDB.Client` 同时覆盖 IoTDB 的两种数据模型：

- **表模型**（`model=table`，默认）：关系表、原生 `TableSessionPool`，以及用
  `client.NewRelationalTablet` 构造的关系 Tablet。
- **树模型**（`model=tree`）：时间序列路径、原生 `SessionPool`，以及用
  `client.NewTablet` 构造的时间序列 Tablet。

每个 `spring.iotdb.<name>` 条目都是一个独立 bean，拥有自己的原生会话池。starter
还提供 Driver 扩展点、TLS、可选启动探针、每实例健康指示器，以及受治理的
`Insert` / `Exec` / `Query` 调用。

## 安装

```bash
go get go-spring.org/starter-iotdb
```

## 快速开始

### 1. 导入

```go
import _ "go-spring.org/starter-iotdb"
```

### 2. 配置

```properties
spring.iotdb.table.model=table
spring.iotdb.table.host=127.0.0.1
spring.iotdb.table.username=root
spring.iotdb.table.password=root
spring.iotdb.table.database=iotdb

spring.iotdb.tree.model=tree
spring.iotdb.tree.host=127.0.0.1
spring.iotdb.tree.username=root
spring.iotdb.tree.password=root
```

`port` 默认是 `6667`。集群或双活部署用
`node-urls=host1:6667,host2:6667` 代替 `host`/`port`；两种地址形式互斥。前缀即实现名：
每个 `node-urls` 条目都要求 host 非空、端口为数字且位于 1..65535，校验在绑定阶段完成。
每个 `spring.iotdb.<name>` 条目都是一个实例，没有 `backend` 判别字段。

表模型通过 `database` 选择数据库；首次打开会话前需要先创建该数据库（example 用一个
管理实例完成这一步）。树模型通过路径寻址，通常把 `database` 留空。

### 3. 注入

```go
import StarterIoTDB "go-spring.org/starter-iotdb"

type Service struct {
    Table *StarterIoTDB.Client `autowire:"table"`
    Tree  *StarterIoTDB.Client `autowire:"tree"`
}
```

### 4. 使用

两种模型共用同一个客户端 API；配置的 `model` 决定背后运行哪一个原生会话池。
Tablet 使用对应模型的构造函数：

```go
// 表模型：关系 Tablet 和表。
tablet, err := client.NewRelationalTablet("readings", []*client.MeasurementSchema{
    {Measurement: "device", DataType: client.STRING},
    {Measurement: "temperature", DataType: client.DOUBLE},
}, []client.ColumnCategory{client.TAG, client.FIELD}, 1)
// ... 设置时间戳和值，然后 RowSize = 1
err = s.Table.Insert(ctx, tablet)

// 树模型：时间序列 Tablet 和设备路径。
treeTablet, err := client.NewTablet("root.iotdb_smoke.d1",
    []*client.MeasurementSchema{{Measurement: "temperature", DataType: client.DOUBLE}}, 1)
// ... 设置时间戳和值，然后 RowSize = 1
err = s.Tree.Insert(ctx, treeTablet)
```

SQL 通过 `Exec` 执行；查询在借用会话仍被占用期间把结果集交给回调：

```go
err = s.Table.Exec(ctx,
    "CREATE TABLE IF NOT EXISTS readings (device STRING TAG, temperature DOUBLE FIELD)")
err = s.Tree.Exec(ctx,
    "CREATE TIMESERIES root.iotdb_smoke.d1.temperature WITH DATATYPE=DOUBLE, ENCODING=PLAIN")

err = s.Table.Query(ctx, "SELECT temperature FROM readings", func(rows *StarterIoTDB.Rows) error {
    for {
        ok, err := rows.Next(ctx)
        if err != nil {
            return err
        }
        if !ok {
            return nil
        }
        value, err := rows.GetDouble("temperature")
        if err != nil {
            return err
        }
        _ = value
    }
})
```

回调返回后 starter 负责关闭结果集并归还会话。每次 `rows.Next(ctx)` 都是受治理的
`fetch` 调用，页拉取与开启查询享有相同的超时、熔断、限流和可观测性。类型读取方法从
内嵌的 `*client.SessionDataSet` 提升而来，不发 RPC；`rows.SessionDataSet` 只作为 raw
逃生口，不要在回调之外保留结果集，也不要对它调用 `Next`/`Close`。

## 核心特性

- **同时支持两种数据模型** — `model=table` 与 `model=tree` 共用一个配置族、一个
  bean 类型和一套生命周期；实例的 `model` 在构建后固定。
- **多实例客户端** — 每个 `spring.iotdb.<name>` 都是独立 bean，各自拥有地址、凭据、
  数据库和连接池配置。
- **原生会话池** — 每实例一个 `TableSessionPool` 或 `SessionPool`，支持容量、单机拨号
  连接超时（集群路径不接收该预算）、等待超时和 RPC 压缩。
- **Driver 扩展点** — 内置 `DefaultDriver` 按 `model` 构建会话池；应用可以贡献自己的
  `Driver` bean，逐条目用 `driver` 选择，或用 `spring.iotdb.default-driver` 统一选择。
- **启动探针 + 健康指示器** — 可选启动探针（`ping=true`，默认关闭）和供
  `starter-actuator` 使用的 `iotdb:<name>` 指示器（`health=false` 可跳过）。starter 自己
  按 `ping-timeout` 墙钟限定探活：到期即返回超时，不依赖驱动是否遵守 context；底层原生
  调用仍会继续（见 `USAGE_CN.md` §3.3）。
- **受治理的调用** — `Insert`、`Exec`、`Query` 及其 `Rows.Next` 页拉取都经 resilience
  执行器运行，限流、熔断、故障注入和重试由共享治理规则配置。传输异常是可重试类别；
  服务端错误是服务端答复，不计为端点故障。写操作（`Insert`/`Exec`）默认不重试，除非
  设置 `retry-writes=true`。
- **TLS** — 共享的 `tls` 配置块启用客户端 TLS 和可选双向 TLS。
- **集群地址** — `node-urls` 把一组 RPC 端点交给客户端的集群/双活模式。
- **服务发现种子地址** — `service-name` + `discovery` 在构造时解析一次端点快照，按
  Endpoint 资格分层排序（非 disabled、健康且未 drain 的优先，其次其它健康端点；没有
  健康端点时先列未 drain 端点，再列其余非 disabled 端点），作为原生会话池的初始节点；
  mesh 模式下忽略服务名、直连固定地址。

## 可观测

starter 只声明每次调用是什么：`db.system=iotdb`、操作词（`insert`、`exec`、`query`、
`fetch`），以及作为 span/日志明细的 SQL 语句。resilience 层发射客户端 span、
`db.client.operation.duration` 与 `db.client.attempt.duration` 直方图、在途
`db.client.active_requests` 计数器，以及一条 tag 为 `_app_iotdb_access` 的访问日志。
未导入 `starter-otel` 时 span 和指标为空操作；访问日志由日志包写出。Tablet 插入没有
SQL 明细，因为客户端库的公开 Tablet API 不暴露目标名。

`HealthCheck` 绕过治理链：就绪探针必须反映后端，而不是限流器或已断开的熔断器，
也不能计入操作指标或熔断统计。

## 设计说明

* **两种模型，一个包装类型。** 两种 IoTDB 数据模型使用不同的会话类型和归还方式。
  starter 用私有适配器拥有这些差异，应用始终只看到 `*Client`。
* **会话所有权。** 表模型会话用自身的 `Close` 归还；树模型会话用
  `SessionPool.PutBack` 归还（`Session.Close` 会关闭连接）。查询结果集在回调结束前
  一直占用借用的会话；starter 负责关闭结果集并归还会话。
* **一次操作一个会话。** 每个 `Insert`、`Exec` 和 `Query` 都借用一个会话并在本次尝试
  结束时归还；重试会借用新会话。
* **context 边界。** 客户端库的插入和非查询方法不接受 context，starter 在开始前检查
  context。`Query` 把 context 截止时间换算成查询请求里的毫秒超时，只有服务端限时，
  客户端读没有 deadline；树模型 `Ping` 虽然接收 context，但上游 thrift 不消费它且无
  socket 超时，截止时间不生效。等待空闲会话受连接池等待超时约束；单机连接受
  `pool.connection-timeout` 约束，但该预算只覆盖拨号与 TLS 握手，`OpenSession` 不受其
  约束；集群 `node-urls`（含 discovery 种子）路径的连接超时为 0。context 与治理
  `timeout` 都不会取消已经在途的原生调用。
* **拒绝 `USE`。** `Exec` 和 `Query` 会在任意语句边界拒绝会话级 `USE`，包括被 SQL
  注释屏蔽后或分号后的语句；注释和引号内的 `use` 不算语句。会话只为一次操作借用后
  归还，会话级 `USE` 不会作用于下一次调用，还可能泄漏给其他借用者。请在实例上配置
  `database`。
* **树模型范围。** 公共 API 覆盖 SQL、Tablet 插入、健康检查和关闭；`InsertRecord` /
  `InsertRecords`、对齐 Tablet、`DeleteData` 和时区设置等树模型专用快捷方法不在包装内，
  仍可通过 `Exec` 执行 SQL。树模型插入调用把 Tablet 交给客户端库排序
  （`InsertTablet(tablet, false)`）。
* **树模型结果列名。** 树模型查询结果包含客户端加的 `Time` 列，服务端的测点名是完整
  路径。请使用 `rows.GetColumnNames()` 返回的名字，或使用按下标读取的方法。
* **服务发现是构造期种子，不上报连接池指标。** 设置 `service-name` 时，Driver 在
  构造期解析一次端点快照，按 Endpoint 资格分层排序（非 disabled、健康且 Weight != 0
  优先，其次其它健康端点；没有健康端点时降级为非 disabled 且 Weight != 0，再其余非
  disabled 端点），把 RPC 端点作为节点列表交给原生会话池；后续端点选择由客户端库负责，
  所以重新发布地址不会重新刷新已运行的连接池。未设置 `service-name` 时
  使用配置的 `host`/`port` 或 `node-urls`。原生会话池不暴露统计数据，因此 starter
  不注册 `connpool` 指标。
* **支持的操作面。** Tablet 插入和结果读取由 `iotdb-client-go` v2 的 API 决定；该模块
  的语义版本就是本 starter 的 API 边界。本模块面向 IoTDB 2.0.x，example 用 IoTDB
  2.0.10 做了真实后端验证。

完整配置、生命周期和排障见 [USAGE_CN.md](USAGE_CN.md)。

## 示例

[examples/basic/](examples/basic/) 是一个自断言冒烟应用：在本地 IoTDB 2.0.10 上创建
表模型和树模型实例，分别写入一个 Tablet，回读两行并检查健康检查路径。它的 `admin`
条目使用单会话、无 database 的连接池，并验证注释形式的 `USE` 被拒绝后不会改变被复用
的会话。它按独立模块构建和测试。

```bash
cd starter/starter-iotdb/examples/basic
docker compose -p gs-iotdb-example up -d
go run .
# 输出：IoTDB round trip OK: table=21.5 tree=22.5
docker compose -p gs-iotdb-example down -v
```

`check.sh` 使用仓库的冒烟辅助函数执行同一流程，并在结束时清理容器。

[examples/governance/](examples/governance/) 让同一个客户端针对前置本地 TCP 代理的
IoTDB，演练可热更新的超时、重试、熔断与限流规则；在该目录运行 `./check.sh`。其他
示例同样自断言：

- [examples/observability/](examples/observability/) —— 无应用侧埋点的 actuator 健康
  探针、OTel 指标与 stdout trace span。
- [examples/load/](examples/load/) —— 通过共享 `loadtest` 工具跑的 Tablet 插入 + 查询
  压测（`-concurrency`、`-duration`）。
- [examples/driver/](examples/driver/) —— 通过 `spring.iotdb.default-driver` 选中的
  自定义 `Driver` bean。
- [examples/discovery/](examples/discovery/) —— 通过 `service-name` 从发现后端解析
  RPC 端点。
