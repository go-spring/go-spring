# starter-elasticsearch 使用说明 — 参考手册

详细使用参考。概述见 [README_CN.md](README_CN.md)。所有行为声明均对照 starter 源码
（`starter.go`、`config.go`、`client.go`、`driver.go`、`health.go`、
`resilience_test.go`）与可运行示例核对（[examples/basic/](examples/basic/) 自校验冒烟；
[examples/discovery/](examples/discovery/)、[examples/driver/](examples/driver/)、
[examples/governance/](examples/governance/)、[examples/load/](examples/load/)、
[examples/observability/](examples/observability/)）。Elasticsearch 语义与 go-elasticsearch v8 API 属于
[客户端官方文档](https://www.elastic.co/guide/en/elasticsearch/client/go-api/current/index.html)
——本文只写 go-spring 增量。

**激活条件**：出现任意 `spring.elasticsearch.*` key（模块为
`gs.Module(gs.OnProperty("spring.elasticsearch"))` 前缀匹配）。`spring.elasticsearch`
前缀即实现名，因此每个 `spring.elasticsearch.<name>` 条目都是一个实例，注册一个名为
`<name>` 的 `*StarterElasticsearch.Client` bean，外加名为 `elasticsearch:<name>` 的
健康指示器。没有 `backend` 判别字段。

---

## 1. 完整工程示例

一个服务同时持有直连实例与 discovery 实例，并接入 actuator + otel。文件树
（对照 examples/basic/ + examples/discovery/ + examples/observability/）：

```
demo/
├── go.mod
├── main.go
├── discovery.go
├── service.go
└── conf/
    └── app.properties
```

**go.mod**（关键依赖，版本随 examples/basic/go.mod）：

```
require (
    github.com/elastic/go-elasticsearch/v8 v8.19.6
    go-spring.org/spring               v1.3.x
    go-spring.org/starter-elasticsearch latest
    go-spring.org/starter-actuator     latest   // 可选：readiness :9370
    go-spring.org/starter-otel         latest   // 可选：真实 trace/metric 导出
)
```

**main.go**：

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-otel"
    "go-spring.org/starter-elasticsearch"
    _ "demo/service"
)

func main() { gs.Run() }
```

**discovery.go** —— 注册 `service-name` 实例所用的 discovery 后端（真实部署在这里接
Consul/Nacos/k8s；见 examples/discovery/discovery.go）：

```go
package main

import (
    "go-spring.org/cloud/discovery"
    "go-spring.org/spring/gs"
)

func init() {
    gs.Provide(func() (discovery.Discovery, error) {
        return discovery.NewStaticDiscovery(discovery.Endpoint{Addr: "127.0.0.1:9200", Healthy: true}), nil
    }).Name("default")
}
```

**service.go** —— 注入 wrapper，执行真实的 index/get/search：

```go
package service

import (
    "context"
    "strings"

    "go-spring.org/spring/gs"
    "go-spring.org/starter-elasticsearch"
)

const indexName = "demo-docs"

type Service struct {
    // 恒为 wrapper 类型 *StarterElasticsearch.Client。它内嵌裸
    // *elasticsearch.Client，API 树（Index/Get/Search/Info、...）与
    // 生命周期方法因此全部原样提升。
    Main *StarterElasticsearch.Client `autowire:"main"`
    Disc *StarterElasticsearch.Client `autowire:"disc"` // discovery 解析节点
}

func init() {
    gs.Provide(func(s *Service) gs.Runner {
        return func(ctx context.Context) {
            // 就绪探测：对集群发一次 Info 请求。
            if err := StarterElasticsearch.HealthCheck(ctx, s.Main); err != nil {
                panic(err) // 集群不可达——快速失败
            }
            body := `{"title":"hello","views":1}`
            _, _ = s.Main.Index(indexName, strings.NewReader(body),
                s.Main.Index.WithDocumentID("1"), s.Main.Index.WithRefresh("true"))
        }
    }).As[gs.Rooter]()
}
```

**conf/app.properties** —— 上面用到的完整配置面（风格复制自
examples/basic/conf/app.properties + examples/observability/conf/app.properties）：

```properties
# --- 直连实例 ---------------------------------------------------------------
spring.elasticsearch.main.addresses=http://127.0.0.1:9200

# --- discovery 实例 ---------------------------------------------------------
# `discovery` 指名解析 `service-name` 的后端 bean（没有默认后端）。`addresses` 与
# `service-name` 同设时静态列表会被忽略并告警；下面的哑地址由 discovery 覆盖。
spring.elasticsearch.disc.addresses=http://nonexistent.invalid:9200
spring.elasticsearch.disc.discovery=default
spring.elasticsearch.disc.service-name=es-cluster
spring.elasticsearch.disc.discovery-scheme=http

# --- actuator + otel（examples/observability/ 风格）------------------------
spring.actuator.addr=127.0.0.1:9370
spring.observability.service-name=demo
spring.observability.trace.exporter=stdout
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0
spring.observability.metrics.path=/metrics
```

**验证**（先起 ES——见 examples/basic/docker-compose.yml；ES 8.15 单节点、关安全，首启最长
120 秒）：

```bash
go run .                          # 默认 ping 关闭时启动成功；设 ping=true 则快速失败
curl -s :9370/readyz | jq .       # components 含 elasticsearch:main 与 elasticsearch:disc
curl -s :9370/metrics | grep -E 'db.client.*elasticsearch'   # duration + in-flight 指标
grep _app_elasticsearch_access app.log | tail -3              # 每请求一条访问日志
# trace.exporter=stdout 把 span 写进标准输出（examples/observability/check.sh 有断言）
```

---

## 2. 装配与时序

### 2.1 bean 生命周期

```
import starter-elasticsearch
  └─ gs.Module(OnProperty("spring.elasticsearch")) 在出现任意 spring.elasticsearch.* key 时触发
        └─ conf.BindEach(p, "${spring.elasticsearch}", ...) → 每个 <name> 条目一份 Config
              （前缀即实现名，每个条目都是实例；`spring.elasticsearch.default-driver`
               对绑定器隐藏，成为 `driver` tag 的默认值）
              ├─ Provide(newClient, ContextArg(), ValueArg(name), ValueArg(c),
              │            TagArg(c.Driver)).Name(<name>).Destroy((*Client).Close)
              └─ health=true 时：Provide health.Indicator，名为 "elasticsearch:<name>"
                     （按名注入 *Client；Probe 调 HealthCheck）

gs.Run()
  ├─ 构造 newClient：
  │    ├─ 若设置了 service-name && !mesh.Enabled() && addresses 非空：
  │    │      告警 addresses 被忽略（节点列表归 discovery）
  │    ├─ 条目 `${driver}` 选中的 Driver bean（内置 DefaultDriver 始终注册；留空继承
  │    │      spring.elasticsearch.default-driver，它也留空则取容器中唯一的 Driver bean，
  │    │      仅当它只有一个时成立——应用自己注册后留空即 "found 2 beans" 启动报错；
  │    │      指定的 bean 不存在则启动失败）
  │    │      → driver.CreateClient(ctx, name, c, runtime)：设置了 service-name 且
  │    │      !mesh.Enabled() 时由 DRIVER 经
  │    │      runtime.DiscoveryResolver(ctx, "elasticsearch", c.Discovery,
  │    │      c.ServiceName, c.Scheme) 解析 c.Discovery 指向的后端并读一次快照
  │    │      → "scheme://host:port" 覆盖 c.Addresses
  │    │      （快速失败：无 `${discovery}` 后端、或该服务无端点）；
  │    │      DefaultDriver 在 newPool(c) 上安装 dynamicTransport 间接层（tls 块与
  │    │      certificate-fingerprint 都在这里映射到连接池），并返回
  │    │      *Client 包装体；NewClient 定身份、派生 service label、构建 picker
  │    │      （discovery 生效时为受治理的 loadbalance.Chain，static addresses 为
  │    │      静态 loadbalance.Pool，CloudID 为 nil），置
  │    │      exec = runtime.ExecutorFor("elasticsearch", serviceLabel, picker,
  │    │      cfg.TimeoutRetry) 并装入 resilience transport（operation 解析器即声明缝）；
  │    │      同时构建并保留走同一 base 连接池的裸探针 client（picker 寻址、不走
  │    │      executor）供 HealthCheck 使用
  │    └─ 仅 ping=true：fail-fast 探测 HealthCheck(ctx, client)——经保留的裸探针 client
  │        （picker 寻址、不走 executor）发一次 Info，受 ping-timeout 约束；失败则释放
  │        client（Close）并中止启动
  ├─ 就绪：指示器转 UP（经 HealthCheck 执行裸 client.Info）
  └─ SIGTERM → Close：exec.Close → pool.CloseIdleConnections → client.Close
```

service-name 无端点会让启动失败。集群不可达只在 `ping=true` 时让启动失败；默认
`ping=false` 时客户端照常构建，连通性问题在首次使用时暴露。

### 2.2 transport 链——精确顺序与理由

每个请求依次穿过以下层。构建后的顺序：

```
elasticsearch API（Index/Get/...）
  → elastictransport（其自带重试被钉死为关：MaxRetries 0 / DisableRetry）；它从池里选一个
      连接，只为填出一个起始 URL
  → dynamicTransport（RWMutex 间接层；包装体换入前直通 http.DefaultTransport）
  → resilience roundTripper，以 `operation` 为操作解析器：在 Execute 入口构造本次调用的
      身份（db.system／db.operation + URL 路径）——一次调用一次声明，覆盖所有 attempt；
      每次 attempt 都会改写到本轮选中的 peer
          executor = observe(resilience(loadbalance(fault)))：每一轮先 Pick 一个 peer
          （排除本次调用已失败的 peer）并在轮末 settle；executor 的发射层（每次 Execute
          的 span + call 级/attempt 级两个 duration 直方图 + outcome 计数 + 访问日志）
          包住整个重试循环
  → 实例自己的 net/http 连接池（newPool：克隆默认 transport 并套用 pool 参数；tls 块落到
      TLSClientConfig，certificate-fingerprint 落到 DialTLSContext；DialContext
      从 chain.RoundFrom 取本轮的 connect-timeout）→ 网络
```

设计理由（源码注释，[client.go]）：

- **starter 只声明，resilience 层发射。** 链上只有一个发射点。`operation`（[client.go]）
  把 method + URL 路径变成 `chain.Operation`；round-tripper 在 Execute 入口把它作为解析器
  调用，executor 发射唯一的 span、两个 duration 直方图、in-flight gauge 与访问日志。
- **操作在 Execute 入口构造，而非 executor 的逐 attempt base 层。** 放进 executor 内部的
  工厂会在每个 attempt 各跑一次；解析器每次调用只读一次，故发射的调用覆盖所有 attempt
  （含重试）。
- **寻址在 executor 内，round-tripper 拨向选中的 peer。** 库的池只提供一个起始 URL；
  resilience round-tripper 把每次 attempt 改写到本轮选中的 peer（`chain.Run` 交给闭包的
  peer），所以重试会重新 Pick、可能落到另一个节点——与其他出站 client 同一套接缝。走
  discovery 的条目用受治理的 `loadbalance.Chain`，静态地址列表用静态池，Cloud ID 则把
  选择留给库。正因如此库自带的重试被钉死为关：治理重试是唯一重试，也正是负责重新寻址的
  那一层。
- **不启用 elastic transport 自带的 OTel 插桩。**
  `elasticsearch.Config.Instrumentation` 过去装 `NewOtelInstrumentation`，会在 esapi 层
  每请求开一个 call 级 client span——同一调用第二个 span，与 resilience 层现在发射的那个
  重复。已删除，使 resilience 层保持唯一发射点。（与 starter-redigo 同一处置：那边砍掉
  redisotel 的逐命令 span、只留非逐调用的池指标；这里的插桩本就是逐调用的，故一并不留。）
- **用 dynamicTransport 而非固定 transport**：ES 的 transport 在构造期固定、事后无法
  在 client 上替换；这层间接让 resilience 策略（Dync）保持可热更，尽管 transport 实例
  本身不可换。槽位用 RWMutex 而非 atomic.Value，因为活跃 round-tripper 是若干不同具体
  类型之一——atomic.Value 版本在第二次 Swap 时 panic，resilience_test.go 正是钉住这
  一点的回归测试。
- **自定义 driver 可能完全没有这些**：只有 DefaultDriver 构建的 client 才拿到
  dynamicTransport；自定义 driver 自带 transport 会静默绕过换入——该实例的声明层与
  resilience 层均不可用。

### 2.3 一次请求走读：带 match 查询的 `Search`

1. 生成的 API 构造 `POST /demo-docs/_search` 并交给传输链。
2. elastictransport 从池里选一个连接，只为填出起始 URL（其自带重试被钉死为关），然后把请求
   交给 dynamicTransport。
3. resilience executor 打开一轮：寻址层 Pick 一个 peer（排除本次调用已失败的 peer），
   round-tripper 把 `URL.Host` 改写到它上面，`operation` 解析器在 Execute 入口命名本次
   调用——span 名与 `db.statement` 是 `POST /demo-docs/_search`（其 URL 路径），`db.operation`
   是 `POST`（有界的那部分），`db.system` 是 `elasticsearch` [client.go]。
4. resilience executor 以 service label 为作用域申请许可，例如
   `elasticsearch:es-cluster` 或 `elasticsearch:http://127.0.0.1:9200`（取首个地址，
   在 `NewClient` 里经 `label.ServiceLabel` 派生）——按集群而非按请求。
   resilience manager 必填——容器始终提供；不存在 unmanaged/仅观测的兜底。
5. 完成时 executor 发射唯一的 span、call 级/attempt 级 duration 直方图与访问日志。
   调用方拿到的与裸 go-elasticsearch 完全一致——包括 4xx 的 `res.IsError()` 响应体；
   只有传输层错误进入异常路径（5xx 由 resilience round-tripper 映射为可触发熔断、
   可重试的错误，cloud/governance/dataplane/outbound/resilience/adapter_http.go:143）。

**每次调用都要传 context。** 它承载这次调用的取消与截止时间，resilience 层打开的操作 span
也继承它——`HealthCheck` 与健康指示器都显式传 context [starter.go, health.go]；
用户代码应使用 `es.Search.WithContext(ctx)` 等。

### 2.4 discovery 寻址——受治理的 chain，启动时播种

设置 `service-name` 且 mesh 模式关闭时，driver 解析条目 `${discovery}` 标签指向的后端，
把端点快照固化进 `c.Addresses` [driver.go]。这次读是**fail-fast 闸门兼库的种子**：服务不可达或
无端点会在构造期失败；而库至少需要一个 URL 才能构造请求。

运行期的寻址走与其他出站 client 相同的受治理接缝：`NewClient` 在同一个 resolver 上装一条
`loadbalance.Chain` [client.go]，每一轮 Pick 一个 peer——命名服务里的变化（节点加入/离开、
整个集群地址被重发布）在下一轮就生效，无需重启。本次调用里已失败的 peer 会被排除，所以重试
会落到别处。注册中心抖动时 chain 保留上一份可用端点集，而不是把片刻前还正常的流量打黑。

静态 `addresses` 走同一套机制的固定 `loadbalance.Pool`：轮次与失败排除照常，但固定集合不挂起。
mesh 模式下由 sidecar 负责发现+LB，静态 Addresses（或 CloudID）原样使用。

---

## 3. 逐 key 行为参考

所有 key 位于 `spring.elasticsearch.<name>.` 下——每个条目都是实例，经
`conf.BindEach` 直接绑定（前缀即实现名，没有 `backend` 判别字段）。没有
observability key——观测无条件开启（见 §3.4 插桩）。

### 3.1 寻址与发现

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|-------------|----------|
| `driver` | string | — | 按名指定装配 client 的 `Driver` bean。留空则取 `spring.elasticsearch.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 | 指定不存在的 bean → 启动报错。存在多个 `Driver` bean 而留空 → 启动歧义报错（`found 2 beans for tag "" and type ...`）。 |
| `spring.elasticsearch.default-driver` | string | — | 族级键，与条目并列（实例不能叫 `default-driver`）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 | 拼错 → 第一个继承它的条目启动失败。该键下写成 map → 启动报错。 |
| `addresses` | list | — | 节点 URL，如 `http://127.0.0.1:9200`（逗号分隔），由静态池选择、每轮带失败排除。`addresses`/`cloud-id`/`service-name` 三者至少配一个（`Config.Validate`）。设置 `service-name` 时静态列表被忽略并告警，节点列表归 discovery；设置 `cloud-id` 时此列表被忽略（客户端侧优先级）。 | 三者全空 → 启动报 "one of addresses, cloud-id or service-name is required"；地址错误 → 首次使用时报错（`ping=true` 时启动报 "failed to reach elasticsearch cluster"）。 |
| `service-name` | string | — | 经已注册 discovery 后端路由：启动期解析一次做播种与 fail-fast，之后每个重试轮从受治理的 loadbalance chain 里 Pick 一个活的端点；覆盖 `addresses`。mesh 模式忽略。⚠ 与 `scheme`/`discovery`/`discovery-scheme` 成组。 | 启动期服务无端点 → 启动报 `discovery %q returned no endpoints`；运行期读注册中心失败 → 保留上一份可用端点集。 |
| `scheme` | string | — | 将 discovery 收敛到单一传输 scheme 的端点。仅在设置 `service-name` 时生效。 | — |
| `discovery` | string | — | 用哪个已注册后端解析 `service-name`。由条目自己声明，没有家族级兜底。 | service-name 已设但未配置或名字无对应 bean → 启动报错。 |
| `discovery-scheme` | string | `http` | 拼到发现的 `host:port` 端点前的 URL scheme（`http`/`https`）。 | scheme 错 → 首探（或首个请求）失败。 |
| `ping` | bool | `false` | 启动连通探活：true 时构造期跑一次 `HealthCheck`（一次 `Info`），出错则启动失败，恢复 fail-fast。默认关闭，使尚未就绪的集群不阻塞启动。 | `ping=true` 且集群已挂 → 启动报 "failed to reach elasticsearch cluster"。 |
| `ping-timeout` | duration | `1500ms` | `ping` 启动探测的预算：一次拨号 + TLS 握手 + 鉴权 + 一个最简请求。只在握手确实慢时调大；服务端没起来应该关 `ping`，而不是拉长等待。 | 太小 → 握手慢的后端启动失败；太大 → 后端宕机时启动缓慢。 |
| `health` | bool | `true` | 本实例是否贡献 `health.Indicator`（名 `elasticsearch:<name>`）供 actuator 就绪/启动探测。置 false 可把该实例排除在聚合健康报告之外。 | `health=false` → `/readyz` 无 `elasticsearch:<name>` 组件。 |
| `cloud-id` | string | — | Elastic Cloud 部署 ID；设置后客户端优先于 `addresses`。 | — |

### 3.2 认证与 TLS

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|-------------|----------|
| `username` / `password` | string | — | HTTP Basic 认证。 | 错误 → 启动 Info 探测报错。 |
| `api-key` | string | — | base64 API key；设置后优先于 username/password。 | 与 basic auth 并设 → API key 静默胜出。 |
| `service-token` | string | — | 服务账号 token 认证。 | — |
| `tls.*` | block | `tls.enabled=false` | 共享 `security.TLSConfig` 块：`tls.enabled`、`tls.cert-file`/`tls.key-file`、`tls.ca-file`、`tls.server-name`、`tls.insecure-skip-verify`。启用后映射到连接池的 `TLSClientConfig`（私有 CA、mTLS、peer 名校验、跳过校验）；是否协商 TLS 仍由 URL scheme 决定（`https://` 地址、CloudID 或 `discovery-scheme=https`）。与 `certificate-fingerprint` 互斥（`Config.Validate`）。 | 证书/CA 文件读不到或解析失败 → 启动报 `elasticsearch: tls`；与 `certificate-fingerprint` 同时启用 → 绑定报冲突。 |
| `certificate-fingerprint` | string | — | CA 证书的 SHA256 hex（32 字节）——无需 CA 文件即可固定自签 HTTPS，在本 starter 自己的连接池里用 `DialTLSContext` 校验对端证书摘要。⚠ 要求 `https://` 地址（或 CloudID），且与启用状态的 `tls` 块冲突。 | 不是合法 SHA256 hex → 绑定报错；指纹不匹配 → TLS 握手报错（`ping=true` 时为启动失败）。 |

### 3.3 传输行为

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|-------------|----------|
| `compress-request-body` | bool | false | 请求体 gzip 压缩。 | — |
| `enable-metrics` | bool | true | 客户端内建 elastictransport 指标开关（schema.json 与代码默认均为 `true`）。 | — |
| `enable-debug-logger` | bool | false | elastictransport 调试日志。 | 开启 → 日志极多，含请求/响应体。 |

客户端自带的重试循环在代码里被钉死为关（`MaxRetries: 0`、`DisableRetry: true`，
[driver.go]）——治理重试是唯一的重试，也是负责重新寻址的那一层；不存在客户端重试 key。

内嵌的 `timeout` / `connect-timeout` / `retry.*` 基线（`resilience.TimeoutRetry`，也出现在
`schema.json` 里）是没有推送规则命中该服务时使用的治理策略种子。`connect-timeout` 在
`newPool` 里按本轮 context 的 `chain.RoundFrom` 应用到拨号。

### 3.4 插桩

本模块**没有插桩配置 key**（没有 level、没有跳过名单）：starter 无条件**声明**每个请求的
身份（[client.go]），resilience 层据此**发射**全部信号。它们都搭乘 starter-otel 安装的
OTel 全局（`spring.observability.*`）。

---

## 4. 验证与故障演练

### 4.1 经 actuator 看健康

```bash
curl -s :9370/readyz | jq .           # components 含 "elasticsearch:main"
docker stop starter-elasticsearch     # 指示器执行 client.Info → 组件转 DOWN
curl -s :9370/readyz                  # 503 OUT_OF_SERVICE
docker start starter-elasticsearch
```

### 4.2 可观测到底发什么

- **指标**（OTel，经 starter-otel 全局），由 resilience 层发射：call 级
  `db.client.operation.duration` 与 attempt 级 `db.client.attempt.duration` 两个直方图，
  以及 in-flight `db.client.active_requests` gauge——属性 `db.system=elasticsearch`、
  `db.operation=<METHOD>`（有界）、`status` = ok/error，均不含 URL 路径。同一层还发
  `resilience.client.calls` 计数器，带 `status` ∈ {ok, error}，以及完备的
  `resilience.error_type` ∈ {rate_limited, circuit_open, bulkhead_full, retry_exceeded,
  call_timeout, no_endpoints, connect_failed, resource_exhausted, context_canceled, unknown}。
- **span**：每请求一个 span，由 resilience 层打开（internal 类型），形如
  `POST /demo-docs/_search`，带 `db.system`/`db.operation` 属性及 `db.statement` = URL 路径。
  验证见 observability 示例：`trace.exporter=stdout` 把 span 写进标准输出，
  `examples/observability/check.sh` 断言导出的 `SpanContext` 带
  `db.system=elasticsearch`；配置 OTLP exporter 时可改查 Jaeger。
- **访问日志**：每请求一行，由 resilience 层写入，tag 为 `_app_elasticsearch_access`
  （`log.RegisterAppTag("elasticsearch", "access")`），按原生级别——失败 → Warn；带捕获
  URL 路径（截断至 512 字节）的成功 → Debug；普通成功 → Info。

```bash
curl -s "127.0.0.1:9090/search" >/dev/null  # 或由应用驱动
curl -s :9370/metrics | grep -E 'db.client.operation.duration|active_requests'
grep _app_elasticsearch_access app.log | tail -1
```

### 4.3 resilience 演练（examples/governance/）

治理规则放在示例自己的文件里，由
[examples/governance/source.go](examples/governance/source.go) 中的 `source.FileSource` bean 接线：
[conf/timeoutretry.properties](examples/governance/conf/timeoutretry.properties)、
[conf/breaker.properties](examples/governance/conf/breaker.properties)、
[conf/ratelimit.properties](examples/governance/conf/ratelimit.properties)。这些规则的 service
标签是 `elasticsearch:es-cluster`（该示例的 discovery 实例）。

运行 governance 示例（`cd examples/governance && go run .` 或 `./check.sh`）：它在应用运行期间
改写各规则文件，并自断言无需重启即可生效——极小的超时使慢 `Info` 调用以
`chain.ErrCallTimeout` 失败，打开后的熔断器使下一次调用以 `chain.ErrCircuitOpen` 被拒绝，
收紧的限流规则使突发调用的一部分以 `chain.ErrRateLimited` 被拒绝。规则文件变化由
`FileSource` 拾取，executor 在新策略下重建。

`-concurrency` 与 `-duration` 是压测二进制
[examples/load/](examples/load/) 的 flag（`go run . -concurrency=16 -duration=5s`）；
governance 示例没有定义 flag。

该示例没有接线故障注入：其 `source.go` 只注册了 timeoutretry、breaker、ratelimit 三个
FileSource。故障规则（`spring.fault.client.rules[]`）来自单独的 fault 文档，由各自的
`Source[fault.Document]` bean 提供（见 cloud/governance/capability/fault 的 README）。

### 4.4 discovery 接线

```properties
spring.elasticsearch.disc.addresses=http://nonexistent.invalid:9200  # 被忽略并告警；节点列表归 discovery
spring.elasticsearch.disc.discovery=default
spring.elasticsearch.disc.service-name=es-cluster
spring.elasticsearch.disc.discovery-scheme=http
```

启动成功且 `HealthCheck` 通过即证明地址来自 discovery 后端而非配置
（[examples/discovery/](examples/discovery/)）。该示例还在运行期重发布后端的端点，并断言下一次
调用到达新端点、无需重启——客户端经受治理的 loadbalance chain 跟随命名服务（§2.4）。

### 4.5 服务端宕机行为

- 启动期：`ping=true` 时 fail-fast——进程以 "failed to reach elasticsearch cluster" 退出；
  默认 `ping=false` 时启动成功，改为首个请求失败。
- 运行期：请求带完整链路（span + 访问日志 + 熔断计数）返回传输错误；`/readyz` 在一个
  探测周期内转 DOWN。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|----------|------|
| 启动报 "failed to reach elasticsearch cluster"（仅 `ping=true` 时） | 地址不可达 / 凭据错误 / 指纹不匹配 / ES 未起完（最长 120 秒） | 修连通性；等 `curl http://127.0.0.1:9200` 通后重启。 |
| 启动报 `discovery ... returned no endpoints` | service-name 在后端不存在，或后端未注册 | gs.Run 前注册后端 bean（命名 discovery.Discovery bean）；核对服务名。 |
| 设了 service-name 的实例启动报未指定 discovery 后端 | 设置了 `service-name`，但 `discovery` 为空或名字无对应 bean | 加 `spring.elasticsearch.<name>.discovery=<后端 bean 名>`；没有默认后端。 |
| 请求内 nil context panic | `http.Request.WithContext` 对 nil context 会 panic | 每次调用传 `WithContext(ctx)`；不用无 context 的 API 变体。 |
| 代码正确却无 span/指标 | 未导入 starter-otel | resilience 层的信号挂 OTel 全局；导入 starter-otel 并配置 exporter。 |
| 没有访问日志 | 日志 tag 被 logger 配置过滤 | 检查 `_app_elasticsearch_access` 的 logger 配置。 |
| 自定义 driver 实例没有熔断/指标 | 只有 DefaultDriver 安装 dynamicTransport | 用 DefaultDriver，或在自定义 driver 里自行安装声明+resilience transport。 |
| 重试次数疑似翻倍 | 不是客户端造成的——客户端重试已钉死为关（`MaxRetries=0` / `DisableRetry=true`） | 检查命中的治理 `retry.*` 规则；不存在可关的客户端重试 key。 |

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key 总数 | 20 个实例 key 加内嵌的 `timeout` / `connect-timeout` / `retry.*` 基线 |
| 其中必填 | `addresses`、`cloud-id`、`service-name` 至少一个（`Config.Validate`） |
| quickstart 前置外部依赖 | 1（Elasticsearch） |
| "注意/坑" 条数 | 5 |

设计说明（审计台账）：

- `service-name` 优先于 `addresses`（后者告警忽略）；走 service-name 的实例经 `discovery`
  指明后端（无默认后端，无家族级兜底）。
- 共享 `tls` 块映射到连接池的 `TLSClientConfig`（CA、客户端证书、server-name、skip-verify），
  是否加密仍由 URL scheme（`https://` 地址或 `discovery-scheme=https`）选择；
  `certificate-fingerprint` 保留为另一种固定自签证书的方式（`DialTLSContext`），与启用状态的
  `tls` 块互斥。
- 自定义 driver 静默丢失 governance + resilience 声明传输层换入——无告警、无 hook。
- 健康指示器每实例默认注册（`health=false` 可关）；启动探活为 opt-in（`ping=true`）。
- `pool.max-lifetime` 接受但不生效：net/http 按空闲时间退役连接，不看总年龄。
