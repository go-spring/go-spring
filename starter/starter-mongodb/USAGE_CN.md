# starter-mongodb 使用说明 — 参考手册

详细使用参考。概述见 [README_CN.md](README_CN.md)。所有行为声明均已对照 starter 源码
（`starter.go`、`config.go`、`client.go`、`run.go`、`driver.go`）与
可运行示例（[examples/basic/](examples/basic/)、[examples/discovery/](examples/discovery/)、
[examples/governance/](examples/governance/)、[examples/load/](examples/load/)、
[examples/observability/](examples/observability/)）核实——文中方括号
为 file:line 抽查点。**MongoDB 语义与 mongo-driver v2 API 属于
[驱动官方文档](https://www.mongodb.com/docs/languages/go/go-driver/current/)**——本文只写
go-spring 的增量。

**激活条件**：出现任意 `spring.mongodb.*` key（模块为 `OnProperty("spring.mongodb")` 前缀
检查）。`spring.mongodb` 前缀即实现名，因此每个 `spring.mongodb.<name>` 条目都是一个
实例，创建一个名为 `<name>` 的 `*StarterMongoDB.Client` bean——包在 `*mongo.Client` 外面的
治理 wrapper，见 §2——并附带名为 `mongodb:<name>` 的健康指示器。没有 `backend` 判别字段。

---

## 1. 完整工程示例

单服务双实例——一个按 URI 直连、一个经服务发现解析——外加健康/actuator、otel、治理。
文件树：

```
demo/
├── go.mod
├── discovery.go
├── main.go
├── service.go
└── conf/
    └── app.properties
```

**go.mod**（关键依赖）：

```
require (
    go.mongodb.org/mongo-driver/v2  v2.6.0
    go-spring.org/spring            v1.3.x
    go-spring.org/cloud             latest
    go-spring.org/starter-mongodb   latest
    go-spring.org/starter-actuator  latest   // 可选：readiness + health
    go-spring.org/starter-otel      latest   // 可选：真实 trace/metric 导出
)
```

**main.go**：

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-mongodb"
    _ "demo/service"
)

func main() { gs.Run() }
```

**discovery.go** —— 公司适配器只注册一次命名服务；此处用静态后端让示例自包含
（取自 [examples/discovery/discovery.go](examples/discovery/discovery.go)）：

```go
package main

import (
    "go-spring.org/cloud/discovery"
    "go-spring.org/spring/gs"
)

func init() {
    gs.Provide(func() (discovery.Discovery, error) {
        return discovery.NewStaticDiscovery(
            discovery.Endpoint{Addr: "127.0.0.1:27017", Healthy: true},), nil
    }).Name("default")
}
```

**service.go** —— 注入 wrapper，每条命令都受治理：

```go
package service

import (
    "context"

    "go-spring.org/spring/gs"
    "go-spring.org/starter-mongodb"
    "go.mongodb.org/mongo-driver/v2/bson"
)

type Service struct {
    // 永远注入 wrapper 类型 *StarterMongoDB.Client：Database 与 Collection
    // 也是 wrapper 类型，每个命令方法都在治理 executor 下运行。
    // 不能按裸 *mongo.Client 注入。
    Main *StarterMongoDB.Client `autowire:"a"`   // URI 直连
    Disc *StarterMongoDB.Client `autowire:"disc"` // 服务发现（service-name）
}

func init() {
    gs.Provide(func(s *Service) gs.Runner {
        return func(ctx context.Context) {
            coll := s.Main.Database("test").Collection("kv")
            _, _ = coll.InsertOne(ctx, bson.M{"key": "k", "value": "v"})
            // 发现客户端同样往返；其地址来自后端而非（占位）URI host。
            _, _ = s.Disc.Database("test").RunCommand(ctx, bson.M{"ping": 1})
        }
    })
}
```

**conf/app.properties** —— 上述用到的完整配置面：

```properties
# --- 直连实例 ---------------------------------------------------------------
spring.mongodb.a.uri=mongodb://127.0.0.1:27017
spring.mongodb.a.max-pool-size=100
spring.mongodb.a.min-pool-size=1
spring.mongodb.a.max-conn-idle-time=5m
spring.mongodb.a.server-selection-timeout=10s

# --- 服务发现实例 -----------------------------------------------------------
# uri host 故意写成不可解析的占位：service-name 接管寻址，
# 连接成功即证明 discovery 已生效。directConnection=true 让驱动停在拨到的
# seed 上，不做自己的副本集拓扑发现（见 §3.1 ⚠ 说明）。
spring.mongodb.disc.uri=mongodb://nonexistent.invalid:27017/?directConnection=true
spring.mongodb.disc.discovery=default
spring.mongodb.disc.service-name=mongo-cluster
spring.mongodb.disc.server-selection-timeout=10s

# --- 治理 ------------------------------------------------------------------
# 规则放在各自的文件里，每个控制面根一个，由 file source 读取并热更新。
# 消费某个 source 的根必须由应用 import（没有任何包聚合这些根——import 图就是扫描）：
#
#   import _ "go-spring.org/cloud/governance/controlplane/ratelimit"
#
# source 的接法见 examples/governance/source.go。规则按实例标签
# （"mongodb:<service-name 或 uri>"）和服务端命令名（db.operation：insert、find、
# update、getMore……）匹配：
#
#   services[0].service=mongodb:mongodb://127.0.0.1:27017
#   services[0].rules[0].action.exact=insert
#   services[0].rules[0].rate-limit=5

# --- actuator + otel -------------------------------------------------------
spring.actuator.addr=:9370
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=9464
spring.observability.metrics.path=/metrics
```

**验证**（先起 MongoDB：`docker run -d -p 27017:27017 mongo:7`；启用 trace 导出时另需
:4317 上的 Jaeger/OTLP collector）：

```bash
go run .                          # server 不可达则启动直接失败（startup ping；需 ping=true，默认关闭）
curl -s :9370/readyz | jq .       # components 含 "mongodb:a" 与 "mongodb:disc"
curl -s :9464/metrics | grep db.client   # 家族统一的 db.client.* 序列，db.system=mongodb
grep _app_mongodb_access app.log | tail -3   # 每条命令一条访问记录
# Jaeger UI（http://localhost:16686）：span 以 find/insert/... 命名，属性 db.system=mongodb
```

可运行示例分别在各自 `check.sh` 里自校验上述能力集：[examples/basic/](examples/basic/)
（HealthCheck + InsertOne/FindOne/UpdateOne）、[examples/discovery/](examples/discovery/)
（服务发现往返）、[examples/observability/](examples/observability/)（actuator 健康探针 +
OTel 指标/追踪 + 访问日志）、[examples/governance/](examples/governance/)（超时/重试、
熔断、限流规则热更新）与 [examples/load/](examples/load/)（共享 `loadtest` 压测）；失败即
非零退出。

---

## 2. 装配与时序

### 2.1 bean 生命周期

```
import starter-mongodb
  └─ gs.Module(OnProperty("spring.mongodb")) 在出现任意 spring.mongodb.* key 时触发
        └─ conf.BindEach("${spring.mongodb}") → 每个 <name> 条目一个 Config
              （前缀即实现名；每个条目都是一个实例）
              ├─ Provide(newClient).Name(<name>).Destroy((*Client).Close)
              └─ 提供 *health.Indicator，名为 "mongodb:<name>"（actuator 聚合 []*health.Indicator）

gs.Run()
  ├─ 构造 newClient [starter.go]：ApplyURI → 超时/池/鉴权 → TLS.BuildClient
  │   → newPickChain（设了 service-name 且非 mesh 时，建带发现的 pick chain）
  │   → SetDialer(dialerWrapper)：普通 net.Dialer，或每条新连接先经 chain Pick
  │   → mongo.Connect
  │   → NewClient(raw, cfg, runtime) [client.go]：serviceLabel = "mongodb:<service-name|uri>"；
  │     exec = runtime.ExecutorFor("mongodb", label, nil, cfg.TimeoutRetry)——四个 authority
  │     合成一个 executor（observe → resilience → 放火；寻址此处为 nil）
  │   → 仅 ping=true：fail-fast 探测 HealthCheck——raw.Ping，绕过 executor
  ├─ readiness：mongodb:<name> 指示器对活 server 跑 HealthCheck（raw.Ping）
  └─ SIGTERM → Close [client.go]：chain.Release（GuardCall 关闭 executor）→ raw.Disconnect
      （发现 chain 不持有资源，发现侧无需释放）
```

### 2.2 seam：wrapper 持有调用

mongo driver v2 **没有逐命令 hook**：options 上只有 `CommandMonitor`（只读观测——返回值被
忽略）和 `Dialer`（按连接），执行路径又是一张具体类型的封闭图（`*mongo.Client`、
`*mongo.Collection`、`*mnet.Connection`）。所以 starter 用和其他所有 client starter 一样
的方式接治理——由我们持有这次调用。`Client`、`Database`、`Collection`、`Cursor` 是
[client.go] 里的 wrapper 类型；每个方法把自己的 SDK 调用放进 [run]（`run.go`），这是它们
共用的唯一 seam：

```go
o := chain.DBOp(ctx, g.prop, "mongodb", op, ns)  // op = 服务端命令，ns = "db.coll"
o.Service = g.service
o.Observe.Log.Tag = accessTag
_, err := chain.Run(ctx, g.exec, o, func(ctx context.Context, _ chain.Peer) (struct{}, error) {
    return struct{}{}, g.next.Run(ctx, kind, op, ns, fn)
})
```

什么都不内嵌——内嵌 `*mongo.Client` 会把 raw 方法提升到 chain 之外。raw 类型通过每个
wrapper 上的 `Raw()` 可达，供 wrapper 未覆盖的子 API 使用（索引、搜索索引、GridFS、
change stream、`Watch`、带 session 参数的变体）；凡走 `Raw()` 的调用既不治理也不观测。

**治理在这里意味着什么，逐 authority：**

| Authority | 逐命令？ | 说明 |
|---|---|---|
| observe | 是 | 以命令命名的 span、`db.client.*`、`_app_mongodb_access`——家族统一的 `DBOp` 词汇 |
| resilience：超时 | 是 | 逐命令 ctx deadline |
| resilience：重试 | 读是，**写否** | 见下面两条护栏 |
| resilience：熔断 | 是 | 真正的逐命令 gate——证据与动作在同一次调用上 |
| resilience：限流 | 是 | 逐命令，与池状态无关 |
| client fault | 是 | 和其他后端一样按轮放火 |
| loadbalance / 寻址 | **否** | 副本集的 server selection 是驱动自己的；端点选择留在建连层（§3.2） |

**两条重试护栏**，都是收窄（`resilience.NoRetry`），因驱动语义而内置：

1. **写操作永不被治理层重跑**，除非实例设置 `retry-writes=true`。驱动自己的
   `retryWrites` 靠 txnNumber 在服务端去重；治理重跑是发出一条**新命令**，回包丢了的
   insert 会落两条。写操作包括：insert、update、delete、findAndModify、bulkWrite、create、drop。
2. **事务内不重跑任何操作**，读也不例外。SDK 自己会在瞬时错误时重跑整个事务回调；治理
   在其中重试会与之交错。事务通过 SDK 自己的 session ctx 看见
   （`mongo.SessionFromContext(ctx).TransactionRunning()`），所以无论事务怎么开启都成立。

事务外的读按配置的策略走；默认 chain 只重试 `net.Error`，而 mongo driver 的错误不是——
所以重试规则需要 `retry.retry-on` 加宽类别（或依赖驱动自己的 retryReads，它已覆盖传输抖动）。

**两处刻意偏离 SDK 签名**。返回结果持有者的方法——`FindOne`、`FindOneAndDelete/Replace/Update`、
`RunCommand`、`Distinct`——把持有者里的错误一并返回：SDK 把失败藏在持有者里，chain 看不见，
熔断器会把失败的命令计成成功。另外 `FindOne` 在调用时就执行命令，不是在 `Decode` 时；
`ErrNoDocuments` 以 err 返回。

### 2.3 一条命令逐层走读：直连实例上的 `FindOne`

1. `coll.FindOne(ctx, filter)` 是 wrapper 的方法；它构造 operation（`find`，statement
   `test.kv`）并进入 chain。
2. chain 的节点依次运行：放火决定本轮是否注入，熔断器放行或拒绝，限流器取令牌，超时设
   ctx deadline，observe 层开 span。被拒绝就在这里返回——`chain.ErrRateLimited` 等——
   命令根本不会发出。
3. 本轮调用 `raw.FindOne(ctx, filter)`；若池里没有空闲连接，driver 经 `dialerWrapper`
   拨号——普通 `net.Dialer`，或设了 `service-name` 时先从发现 chain Pick（[starter.go]）。
   这次拨号不治理：它是驱动的建连，不是命令。
4. 回包结束本轮：span 关闭，`db.client.*` 记时长，发一条 `_app_mongodb_access`
   （失败 Warn / 带 statement 的成功 Debug），熔断器按结果结算。wrapper 返回持有者及其错误。
5. **复用池中连接对步骤 1–2、4 没有任何影响**——治理是逐命令的，不是逐连接的。

---

## 3. 逐 key 行为参考

实例 key 位于 `spring.mongodb.<name>.`——每个条目都是实例，经 `conf.BindEach` 直接
绑定（前缀即实现名，没有 `backend` 判别字段）。没有 observability key——观测无条件开启
（见 §3.3）。

### 3.1 连接与寻址

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|-------------|----------|
| `uri` | string | — | **必填**（expr `$ != ''`）。经 `ApplyURI` 解析；下方字段在非零（或启用）时覆盖 URI 里的同名驱动选项——包括带默认值的项：`dial-timeout` 默认 10s、`max-pool-size` 默认 100、`min-pool-size` 恒下发 0；`tls` 启用时用共享 TLS 块整份替换 URI 的 TLS 选项。 | 缺失/为空 → 绑定期启动报错。 |
| `username` | string | — | 非空时由 username/password/auth-source/auth-mechanism 组成 `options.Credential` [starter.go:147-154]。为空 → 凭据完全取自 URI。 | 设了 username 漏了 password/auth-source → 首次使用时认证失败（`ping=true` 时则为启动 ping）。 |
| `password` | string | — | 上述凭据一部分。⚠ 仅与 `username` 一起生效。 | — |
| `auth-source` | string | — | 凭据校验库，如 `admin`。⚠ 仅随 `username`。 | 库错 → 首次使用时（`ping=true` 时为启动 ping）报 "Authentication failed"。 |
| `auth-mechanism` | string | — | 如 `SCRAM-SHA-256`；空 = 驱动自动协商。⚠ 仅随 `username`。 | 不支持的机制 → 首次使用时（`ping=true` 时为启动 ping）报错。 |
| `dial-timeout` | duration | `10s` | 驱动建连超时（`SetConnectTimeout`，同时用作拨号器 `net.Dialer` 的 Timeout [starter.go:134-136,180,197]）；0 不传给驱动，用驱动默认。启动探活的预算由 `ping-timeout` 控制。治理基线的 `connect-timeout` 是内嵌 `resilience.TimeoutRetry` 的同名键（见末行），与此键互不影响。 负值在绑定期报错。 | 过小 → 慢网络下建连超时。 |
| `server-selection-timeout` | duration | `0` | 0 = 驱动默认（30s）。驱动等待合适 server 的时长。 负值在绑定期报错。 | 过小 + 发现延迟 → "server selection timeout"。 |
| `max-pool-size` | uint64 | `100` | 每 server 最大连接数。0 本意为用默认——但 starter 未设时显式传 100。 | 过小 → 操作排队等池位。 |
| `min-pool-size` | uint64 | `0` | 最小池内连接（恒应用，含 0）。 | — |
| `max-conn-idle-time` | duration | `0` | 0 = 不限；如 `5m` 清理空闲连接。⚠ 配 `service-name` 时有限值可在不重启的情况下把连接逐步迁到新端点。 负值在绑定期报错。 | `0` + 发现 → 连接在被踢掉的端点上滞留到断开。 |
| `service-name` | string | — | 经已注册的发现后端解析地址；每次建连由 resolver-backed（`Chain.Pick`）拨号替代 URI host [starter.go:168-200]。⚠ **绕过 MongoDB 自身拓扑发现**（副本集/mongos）——驱动拨命名服务给出的地址；需在 URI 配合 `directConnection=true`（[config.go:75-82]）。mesh 模式下忽略（sidecar 负责发现+LB）。 | 副本集 URI 不加 `directConnection=true` → "no such host"/拓扑报错；占位 URI 只有在 resolver/chain 真被咨询时才能证明发现生效。 |
| `scheme` | string | — | 把发现端点收窄到一种传输 scheme（如 `tls`）。仅 service-name 生效时被咨询。 | — |
| `discovery` | string | — | 用哪个已注册发现后端解析 service-name。由条目自己声明，没有家族级兜底。 | service-name 已设但未配置或名字无对应 bean → 启动报错。 |
| `tls.*` | group | off | 共享 `security` 块（enabled/ca-file/cert-file/key-file/server-name/insecure-skip-verify）；`TLS.BuildClient` 报错直接失败启动 [starter.go:155-164]。enabled=false → 不启 TLS，除非 URI 自己要求（`mongodb+srv://` / `tls=true`）。 | 配一半 → 启动报 "mongodb: build TLS"。 |
| `ping` | bool | `false` | 启动连通探活：true 时构造期 ping 一次 server（`HealthCheck`），不可达则启动失败，恢复 fail-fast。默认关闭，使尚未就绪的 server 不阻塞启动——连通问题推迟到首次使用暴露。 | `ping=true` 且 server 已挂 → 启动报 `mongodb: ping <uri>: ...`。 |
| `ping-timeout` | duration | `1500ms` | `ping` 启动探测的预算：一次拨号 + TLS 握手 + 鉴权 + 一个最简请求。只在握手确实慢时调大；服务端没起来应该关 `ping`，而不是拉长等待。 | 太小 → 握手慢的后端启动失败；太大 → 后端宕机时启动缓慢。 |
| `health` | bool | `true` | 本实例是否贡献 `health.Indicator`（名 `mongodb:<name>`）供 actuator 就绪/启动探测。置 false 可把该实例排除在聚合健康报告之外。 | `health=false` → `/readyz` 无 `mongodb:<name>` 组件。 |
| `retry-writes` | bool | `false` | 解除治理层对写命令（insert/update/delete/findAndModify/bulkWrite/create/drop）的不重跑护栏。默认关闭：驱动自己的 retryable writes 靠 txnNumber 在服务端幂等，治理重跑是一条**新命令**——回包丢了的 insert 会落两条。 | `true` + 非幂等写 + 重试规则 → 重复写入。幂等由配置者自己负责。 |
| `timeout`、`connect-timeout`、`retry.*` | 组 | 保守下限 | 每条命令在没有推送规则命中实例标签时跑的静态超时/重试基线；推送的规则优先。与其他 client starter 同形（[resilience.TimeoutRetry]）。 | — |

### 3.2 resilience / fault（治理规则文件，不在实例前缀下）

策略 key 放在治理规则文档里——每个控制面根一个文件，由 file source 读取并热更新（接线见
[examples/governance/source.go](examples/governance/source.go)）。**根必须由应用 import**——
没有任何包聚合它们；Go 的 import 图就是组件扫描：

```go
import (
    _ "go-spring.org/cloud/governance/controlplane/ratelimit"
    _ "go-spring.org/cloud/governance/controlplane/circuitbreaker"
    _ "go-spring.org/cloud/governance/controlplane/timeoutretry"
    _ "go-spring.org/cloud/governance/controlplane/fault"
)
```

规则按 wrapper 在每次调用上声明的两个坐标匹配：实例标签 `mongodb:<service-name|uri>`，
以及作为 `db.operation` 的服务端命令名（`insert`、`find`、`update`、`delete`、`getMore`、
`aggregate`、`count`、`distinct`、`findAndModify`、`drop`、`create`、`ping`、
`listDatabases`、`listCollections`、`runCommand`、`bulkWrite`）。规则**逐命令**生效：
熔断器因命令失败而打开，下一次调用不经往返直接拒绝；限流器按每秒命令数封顶，与池状态
无关；放火按轮触发。§2.2 的两条重试护栏始终叠加在规则之上。

实例上的静态基线——`timeout`、`connect-timeout`、`retry.*`（内嵌的 `resilience.TimeoutRetry`）
——是没有推送规则命中该标签时命令所用的策略；推送的规则优先。

**端点选择由同一标签治理，作用在建连层。** 发现模式下 chain 带一个 suspension tracker，
随 `lbMgr.Chain(resolver, label)` 注册在 `mongodb:<service-name|uri>` 下，所以
`spring.governance.client.loadbalance.services[N].balancer`（round_robin / least_conn /
consistent_hash / weighted / random / p2c）、`zone-aware` 开关、以及 `request-failures` /
`suspend-for` 会**从头重建 chain**——下一次拨号跑新策略、用新的 balancer 与 tracker，不重启、
不重拨已有连接。直连（仅 URI）实例没有候选集，这些 key 对它们无效。⚠ 拨号器唯一的结果
信号就是拨号本身，所以 `request-failures` 驱逐的是持续拒绝**连接**的实例；逐命令结果喂的是
上面的熔断器，不是 picker。`consistent_hash` 与 `zone-aware` 需要应用按调用声明
`chain.Options.HashKey` / `chain.Options.Zone`（用 `chain.WithOptions` 绑定），但 MongoDB 的
chain 在连接拨号时选路，那里不读取调用方 options，因此这两个策略在此退化为：
`consistent_hash` 等同轮询，`zone-aware` 直通给底层策略。见 `cloud/governance/README.md` §3.1。

### 3.3 可观测性

**没有模块级可观测配置 key**（没有 level、跳过列表、参数截断）：观测常开。每个被包装的命令
都为框架唯一的发射器声明一个 `db` operation——和其他所有 client starter 用的是同一个——
所以不存在模块本地桥接。trace 与 metric 搭乘 starter-otel 安装的 OTel 全局
（`spring.observability.*`）；没有 starter-otel 时为 no-op。

词汇是家族统一的（`chain.DBOp`）：有界的 `db.system=mongodb` + `db.operation=<命令>` 标签；
命名空间（`db.coll`）作为 `db.statement` 只进 span 与日志，绝不进指标标签；span 以命令命名；
访问记录带 `status` / `duration_ms` / `resilience.error_type`。只有你发起的调用会被观测——
driver 自己的内部命令（`hello`、心跳）不会，这点不同于 CommandMonitor。

没有 `driver` key——本 starter 没有 driver 注册表（[driver.go]）。

---

## 4. 验证与故障演练

### 4.1 经 actuator 看健康

```bash
curl -s :9370/readyz | jq .      # components 含 "mongodb:a"、"mongodb:disc"
docker stop <mongo>              # 指示器跑 HealthCheck（client.Ping）→ 组件翻 DOWN
curl -s :9370/readyz             # 503 OUT_OF_SERVICE
docker start <mongo>
```

指示器默认每实例注册（[starter.go:92-98]）；置该实例 `health=false` 可跳过。

### 4.2 观测到底产出什么

```bash
curl -s :9464/metrics | grep db.client
# db.client.operation.duration...{db.operation="find",db.system="mongodb",status="ok"}
# db.client.active_requests{db.operation=...,db.system="mongodb"}
grep _app_mongodb_access app.log | tail -1
# system=mongodb service=mongodb:<uri> db.operation=find db.statement=test.kv status=ok duration_ms=1.2 ...
```

- span：以服务端命令命名（`find`、`insert`、`getMore`），kind Internal，属性
  `db.system=mongodb`、`db.operation=<命令>`、`db.statement=<db.coll>`（截断 512 字节）。
  指标标签是 `db.system` + `db.operation` + `status`；`db.statement` 永不进标签。
- 启动 ping **不**观测——它刻意绕过 executor（就绪检查要反映后端，而不是熔断器）。

### 4.3 逐命令限流演练（examples/governance）

`conf/ratelimit.properties` 初始把 `find` 的 `rate-limit` 设为 0（该阶段关闭）；示例在运行中
把规则改成 `find` 封顶 2/s，等 1.1 秒让令牌桶预热，再连续发起 15 次 `FindOne`，断言至少有
一次以 `chain.ErrRateLimited` 返回——拒绝发生在命令发出前，与池状态无关。随后恢复初始规则
文件。规则文件热更新，无需重启。

### 4.4 熔断 + 超时演练（examples/governance）

`conf/timeoutretry.properties` 初始给所有命令 2s 超时、最多重试 1 次；`conf/breaker.properties`
初始错误阈值 100、打开 1s。示例在运行中先推入 `timeout=100ms`、重试 0 次的规则，用带
`$where` sleep 500ms 的慢 `FindOne` 断言得到 `chain.ErrCallTimeout`；再推入阈值为 1 的熔断
规则，同一慢查询直接以 `chain.ErrCircuitOpen` 返回（不落到 MongoDB）；推入不触发的熔断规则
并恢复超时预算后调用重新成功。规则文件热更新，无需重启。

### 4.5 发现地址回收

扩缩/迁移后端实例；每条**新**连接都向 resolver-backed 的 `loadbalance.Chain` 要活端点。配
`max-conn-idle-time=5m`，池在该窗口内无重启完成迁移。用 `_app_mongodb_access` 记录验证，或
停掉旧端点看 `mongodb:<name>` 健康保持 UP。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|----------|------|
| 启动报 `mongodb: ping <uri>: ...` | server 不可达 / 凭据错 / TLS 不匹配——fail-fast ping 仅在 `ping=true` 时执行（默认关闭） | 修连通性/凭据；`ping-timeout` 约束探测时长；或去掉 `ping` 把失败推迟到首次使用。 |
| 绑定期对 `uri` 启动失败 | `uri` 为空——expr 校验非空 | 设置 `spring.mongodb.<name>.uri`。 |
| 启动报 "build TLS" / "build discovery resolver" | `tls.*` 配了一半；`discovery` 指向未注册后端 | 补全 security 块；init 里注册命名后端 bean。 |
| 发现客户端报 "no such host" / 拓扑错误 | `service-name` 绕过驱动拓扑发现 | URI 加 `directConnection=true`；副本集/mongos URI 则放弃 service-name。 |
| 爆发时操作报 `ErrRateLimited` | 实例标签上有限流规则 | 调高规则的 `rate-limit`，或删掉规则。逐命令生效——池大小无关。 |
| 规则不生效 | 消费该 source 的控制面根没有被 import | `import _ "go-spring.org/cloud/governance/controlplane/<root>"`（§3.2）。 |
| 规则配了重试，写操作却从不重试 | 符合设计——契约 1（§2.2） | 实例设 `retry-writes=true`，并自己保证幂等。 |
| 事务内的读从不重试 | 符合设计——契约 2（§2.2） | SDK 重跑整个事务回调；无需配置。 |
| `coll.FindOne(...)` 返回了 error 却结果非 nil | wrapper 把持有者里的错误一并返回（§2.2） | 先看 `err`；`ErrNoDocuments` 表示无匹配。 |
| `Collection` 上找不到方法 X | 不在被包装的子集里（索引、GridFS、`Watch`、带 session 的变体） | `coll.Raw().X(...)`——不治理也不观测。 |
| 命令正常但无 span/metric | 未导入 starter-otel——信号搭乘 OTel 全局 | `_ "go-spring.org/starter-otel"` + `spring.observability.*`。 |
| 注入 `*mongo.Client` 失败 | bean 是 wrapper `*StarterMongoDB.Client` | 注入 wrapper 类型。 |

---

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key 总数 | 19 个实例 key + tls 组 |
| 其中必填 | 1（`uri`） |
| quickstart 前置外部依赖 | 1（MongoDB） |
| "注意/坑" 条数 | 4（directConnection、写重试护栏、事务护栏、Raw() 不治理） |

设计说明（审计台账）：

- `service-name` 静默关闭驱动拓扑发现，还需用户配合 `directConnection=true`——starter
  无法替用户注入（URI 不透明）。
- 健康指示器每实例默认注册，可用 `health=false` 关闭；启动探活则是相反的默认——除非
  `ping=true` 否则关闭。
- 治理经 wrapper 逐命令生效（2026-12-01）。更早的建连层设计——以及它之前的命令监视器
  桥接——已被替换：驱动唯一的逐命令 hook 是只读的 `CommandMonitor`，其 `Deployment` seam
  已标记废弃且只参与选服务器，所以"持有调用"是仅剩的 seam。被包装的子集是
  client/database/collection 命令加 `Cursor`；索引、搜索索引、GridFS、change stream 与
  `Watch` 走 `Raw()` 是决策而非遗漏。
- 两条重试护栏（写、事务）是收窄且无条件的；它们是驱动的语义，不是策略选择。
  `retry-writes` 由配置者声明以解除第一条。
- 健康指示器 Provide 依赖 `gs.TagArg(name)` 按名取 wrapper——今天正确，但再出现一个
  Client 类型 bean 家族会让该 tag 产生歧义。
