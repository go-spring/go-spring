# starter-http/client 使用说明 — 参考手册

详细使用文档,概览见 [README_CN.md](README_CN.md)。所有行为声明均已对照 starter 源码
(`starter.go`、`config.go`、`driver.go`)、装配器 `transport.go`、
发送 seam `stdlib/httpclt/httpclt.go` 及可运行的 [examples/load/](examples/load/)(自断言冒烟)、
[examples/basic/main.go](examples/basic/main.go)、[examples/observability/](examples/observability/) 核实。**HTTP 语义归
[net/http](https://pkg.go.dev/net/http),trace 语义归
[W3C Trace Context / OTel](https://opentelemetry.io/docs/specs/otel/trace/)**——本文只写
go-spring 增量:分派、服务发现/负载均衡、韧性/治理、可观测。

**激活条件**:模块由 `gs.OnProperty("spring.http-client")` 激活,并用
`conf.BindEach("${spring.http-client}")` 绑定每个条目(starter.go)。前缀即实现名,因此没有
`backend` 判别字段。每个 `spring.http-client.<name>` 配置项成为一个 route bean——以条目名命名,
持有自己的 target(addr 或 service-name)与装配好的 transport——由路由表收集。韧性/故障策略
不在这里配置——进程级 `spring.governance.*`(见 cloud/governance/controlplane/source 的
USAGE_CN.md)。

---

## 1. 完整工程示例

一个客户端以两种方式调用后端——直连地址 + 服务发现/负载均衡——并带熔断保护与
trace 传播,与冒烟验证过的 [examples/load/](examples/load/) 同构。文件树:

```
demo/
├── go.mod
├── main.go
├── backend.go
└── conf/
    └── app.properties
```

**go.mod**(关键依赖):

```
module demo

require (
    go-spring.org/spring             v1.3.x
    go-spring.org/starter-http/client latest
    go.opentelemetry.io/otel          v1.45.0
)
```

**main.go**:

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-http/client"
    // 由 gs-http-gen 从 .idl 生成;只持有一个 Target
    "demo/proto"
)

func main() { gs.Run() }
```

**backend.go** ——进程内后端 + 静态 discovery 后端(真实场景换成 starter-discovery-etcd
等 discovery starter):

```go
package main

import (
    "fmt"
    "net/http"

    "go-spring.org/cloud/discovery"
)

const (
    addrBackendA = "127.0.0.1:9471"
    addrBackendB = "127.0.0.1:9472"
    serviceName  = "greet-svc"
)

func init() {
    // 注册名 "static" 与配置里 discovery=static 对应;被发现模式客户端经
    // discovery.Loader 读取它。
    gs.Provide(func() (discovery.Discovery, error) {
        return discovery.NewStaticDiscovery(
            discovery.Endpoint{Addr: addrBackendA, Healthy: true},
            discovery.Endpoint{Addr: addrBackendB, Healthy: true},), nil
    }).Name("static")
    startBackend(addrBackendA, "backend-A")
    startBackend(addrBackendB, "backend-B")
}

func startBackend(addr, servedBy string) {
    mux := http.NewServeMux()
    mux.HandleFunc("/greet", func(w http.ResponseWriter, r *http.Request) {
        w.Header().Set("Content-Type", "application/json")
        fmt.Fprintf(w, `{"message":"Hello, %s!","servedBy":%q}`,
            r.URL.Query().Get("name"), servedBy)
    })
    go func() { _ = http.ListenAndServe(addr, mux) }()
}
```

调用侧——生成式客户端——自动骑在已安装的 transport 上,无需注入:

```go
// 生成式客户端(gs-http-gen 产物):Target 即路由 key。
direct := &proto.Client{Target: "127.0.0.1:9471"}   // 直连模式
lb     := &proto.Client{Target: "greet-svc"}          // 发现模式
```

**conf/app.properties** ——上面用到的完整注释配置面:

```properties
# --- 声明式 HTTP 客户端 --------------------------------------------------------
# 每项向覆盖 httpclt.DoRequest 的进程级 transport 贡献一条路由;生成的
# proto.Client 只持有 Target,切换寻址方式纯靠改配置。

# (1) 直连:钉死到单个后端实例,不走发现。
spring.http-client.direct.addr=127.0.0.1:9471

# (2) 服务发现 + 负载均衡:按逻辑服务名路由。
# LB 策略与端点剔除是该 entry 的治理规则(spring.governance.client.loadbalance.services[N].balancer / .request-failures),
# 不是这里的 key —— 见下文。
spring.http-client.discovered.service-name=greet-svc
spring.http-client.discovered.discovery=static

# (3) 韧性守卫路由:策略在进程级 spring.governance.* 下。
# 内置 DefaultDriver 连续失败 2 次后熔断,持续 30s。
spring.http-client.guarded.addr=127.0.0.1:9473
# NOTE: governance RULES go in conf/{timeoutretry,breaker,ratelimit}.properties, wired by the examples/governance/source.go (see cloud/governance/controlplane/source's USAGE).
spring.governance.client.resilience.error-threshold=2
spring.governance.client.resilience.open-duration=30s

```

**验证**(在 `demo/` 下):

```bash
go run . &
# 直接探活两个健康后端:
curl -s '127.0.0.1:9471/greet?name=Ada'   # {"message":"Hello, Ada!","servedBy":"backend-A"}
curl -s '127.0.0.1:9472/greet?name=Ada'   # 同上,servedBy backend-B
kill %1
```

仓库自带的自断言冒烟:`cd starter/starter-http/client/examples/load/ && ./check.sh`
(额外断言轮询打散、trace 传播与熔断打开)。

---

## 2. 装配与时序

### 2.1 bean 生命周期

```
import starter-http/client
  └─ gs.Module(gs.OnProperty("spring.http-client"), BindEach)   [starter.go]
        │  每个条目都是实例（无 backend 判别字段）
        │
gs.Run()
  ├─ 配置绑定:每个 ${spring.http-client.<name>} → Config
  │    Validate() 绑定时校验:addr|service-name 二选一(config.go);
  │    设置了 service-name 即由它路由 → `NewTransport` 发现臂要求 discovery(感知 mesh)
  ├─ installDispatch:每个条目 provide 一个 route bean
  │    (assembleTransport() → route{target, rt});路由表将其收集起来,并替换
  │    httpclt.DoRequest 为一个按调用方 Metadata.Target 取 route 的 hook。
  │    日志:"http client initialized, routes=N"
  │    (Rooter bean → 即使无人注入也会实例化)
  ├─ 运行期:请求经已安装的 transport 分派
  └─ 停机:每条路由的 Close() 释放各自的 discovery watch 与 executor
```

无论配置多少条目,进程内只有**一个** DoRequest 替换:配置多维、路由表单一,每个条目是
一条按路由身份(设了 `service-name` 就是它,否则 `addr`)索引的路由(routeKey,starter.go)。

### 2.2 transport 链 ——精确嵌套顺序与理由

每条路由从外到内(assembleTransport,starter.go;`NewTransport`,transport.go):

```
自定义 driver 包裹(最外层:嵌 DefaultDriver 后包裹装配产物)
  → trafficTransport        (逐请求注入 X-Traffic 标记 header)
  → resilience roundTripper (executor:每次调用 observe( resilience( loadbalance( fault( rawExec ) ) ) ))
  → balancedTransport | fixedHostTransport   (LB 选点 + host 改写 | 钉到 addr)
  → otelhttp.NewTransport(http.DefaultTransport | tls.enabled 时为配置过 TLS 的克隆)
  → 网络
```

设计理由(均引自源码注释,已核实):

- **otelhttp 包在 base 之上(由 `NewTransport` 完成)**:trace 传播由 `NewTransport` 自己
  叠加——可观测(trace、fault 注入、observe 包装)都在那里装配,starter 只做
  配置绑定。每次尝试——含重试——都被 trace 并注入 `traceparent`。
- **discovery/LB 在 resilience 之下**:重试重新挑端点、熔断按逻辑服务名归键
  (`NewTransport` 的 resilience 一步,transport.go:227)。熔断按逻辑调用计数,重试在实例级
  失败后会换实例。
- **resilience 包住 balanced transport**:`resilience.NewRoundTripper(base, exec, service, prop, func(req *http.Request) chain.Operation { return callFor(req, prop) })`
  ——service 标签是 `label.ServiceLabel("http", ServiceName, Addr)`(transport.go:341-346),
  与策略解析用的是同一个标签,所以限流/熔断状态和 driver 的规则名同武装它的 governance 规则一致。
  每个 client 一个标签:改写 host 换实例发生在更下一层(transport.go:180-221),不会泄进标签。
- **traffic 在 resilience 之上**:每次重试尝试都携带标记(header 设在原始请求上,重试
  循环复用它);在用户 middleware 之下以便 wrapper 仍可覆盖(transport.go:291-298)。
- **executor 栈序 `observe(resilience(loadbalance(fault(rawExec))))`**(transport.go 默认包装):fault 注入在真实
  executor 重试循环**之内**——"a fault flows through retry/breaker/timeout/Fallback
  exactly as a real downstream failure would"(fault/executor.go:28-34)——observe 在外层
  记录最终结果。因为 otelhttp 已经在 executor 之下打开调用 span,这一层的 observe 经
  `ExecutorFor(..., WithTransportSpan())` 装配:只发指标和访问日志,不再开第二个 span。
- **熔断按逻辑调用计数而非按尝试**(历史 bug 已修):executor 在重试循环结束后对整个
  `Execute` 只记录一次熔断结果,"rather than once per attempt … which would trip the
  circuit far faster than the configured ErrorThreshold … implies (the 'resilience on =>
  breaker trips instantly' symptom)"(resilience/executor.go)。限流器仍按尝试
  计费——每次尝试都是真实的下游请求。

### 2.3 一次请求逐层走读

`proto.Client{Target: "greet-svc"}.Greet(ctx, req)`:

1. 生成式客户端构造 `httpclt.Metadata{Target: "greet-svc", ...}` 调
   `httpclt.ObjectResponse` → `doRequest` 设 `req.Host = req.URL.Host = Target`、
   `req.URL.Scheme = Schema`(httpclt.go:132-139)→ `httpclt.DoRequest`——唯一发送
   扩展点,默认实现是 `http.DefaultClient`(httpclt.go:94)。
2. starter 的替换实现按 `meta.Target` 查路由表,再用该条目的 transport 驱动请求;**该 target
   无路由 → 请求时报错 `http-client: no transport for target <target>`**。查表放在这一层而不是
   RoundTripper 里,是因为 net/http 只把 `*http.Request` 交给 transport——在这一层路由才能让
   声明的 Target 直接当键,同时也让重定向的每一跳都留在调用起始的那条路由上。
3. trafficTransport 当且仅当 `traffic.IsLoadTest(ctx, prop)` 时注入压测标记 header。
4. executor 把整个 round-trip 作为一次受保护调用执行:一个 `timeout` 期限罩住**整通**调用,
   其下是 限流 → 熔断闸门 → 带退避的重试循环——各轮共用这一个预算;
   熔断对整个调用只记录**一次**结果(§2.2)。
5. balancedTransport `chain.Pick()` 选一个存活实例(round_robin 等),克隆请求并把
   `URL.Host`/`Host` 改写为实例地址,把结果回报给链——least-conn 统计与
   outlier suspension 因此能看到每次调用(`loadbalance.Wrap`,transport.go:278)。
6. otelhttp transport 打开 client span、注入 `traceparent`、建连。
7. 响应回卷:otelhttp 的 span 结束,observe 层记录调用与尝试指标(`http.client.*`、
   `resilience.client.calls{...}`),并出访问日志(失败 `Warn`,成功 `Debug`——HTTP 操作声明了
   静默成功)。
8. 直连模式下第 5 步换成 `fixedHostTransport` 把每个请求钉到 `addr`——链上同一位置,
   两种寻址模式下 resilience 与调用侧行为完全一致(transport.go:213-222)。

### 2.4 扩展点:driver bean(driver.go)

传输装配由 `Driver`(接口,driver.go)负责。每条配置项都经其自身选择的 Driver 装配(在
`assembleTransport` 内解析)。starter 无条件把内置的 `DefaultDriver`(标准
`NewTransport` 装配)注册为容器 bean——它不是可选 bean,也不存在"回退到它"一说。
选择按条目解析:`spring.http-client.<name>.driver = <bean 名>` 指定该实例的 Driver bean;
默认留空表示容器中**唯一**的 `Driver` bean,仅当只有内置 `DefaultDriver` 时成立。应用自己
注册了 `Driver` 后留空即启动歧义报错(`found 2 beans for tag "" ...`):容器不会替用户挑一个,
须写明用哪个 bean。指定的 bean 不存在同样启动失败。模块注册实现,配置选用哪个——因此不同
实例可以走不同 driver:

```go
func init() {
    gs.Provide(func() StarterHTTPClient.Driver {
        return authDriver{}   // 嵌 DefaultDriver + 包 RoundTripper 以"增强",或自建 StarterHTTPClient.NewTransport 以"整体替换"
    }).Name("auth")            // 再写一次 spring.http-client.default-driver=auth，或只在经它装配的条目上写 <name>.driver=auth
}
```

契约是家族形状 `CreateTransport(ctx, name, config, runtime) (*Transport, error)`:
`${discovery}` 标签挂在 `config.Discovery` 上,由 driver 从 `runtime.Directory` 解析;
`*Transport` 是装配好的 `http.RoundTripper` 加 `Close()`,starter 把 `Close` 注册为 route bean 的
destroy 钩子。

- **增强默认**:自定义 driver 嵌 `DefaultDriver`(其内委托 `NewTransport`),包裹返回的
  `Transport.RoundTripper`——加 auth header、自定义 metric、请求过滤;`Close` 照常生效。
- **整体替换**:完全自建 transport——如带自定义 `Base` 的 `StarterHTTPClient.NewTransport`(代理、
  连接池调优),它的 `Close` 就是返回的 teardown。绕过 `NewTransport` 自建的 transport 用
  `&StarterHTTPClient.Transport{RoundTripper: rt}` 返回;持有需要释放的资源时让 RoundTripper 实现
  `io.Closer`。

---

## 3. 逐 key 行为参考

`spring.http-client.<name>.*` 下的 key(已用 `grep -rhoE 'value:"[^"]+"'` 双向核对,
两边均无多余项):

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|-------------|----------|
| `driver` | string | "" | 按名指定装配该实例的 Driver bean。留空则取 `spring.http-client.default-driver`；它也留空则取容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver` 时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。 | bean 名未知 → 启动报错。存在多个 `Driver` bean 而留空 → 启动歧义报错（`found 2 beans for tag "" and type ...`）。 |
| `spring.http-client.default-driver` | string | "" | 族级键，与条目并列（实例不能叫 `default-driver`）：所有自身 `driver` 留空的条目都经它指定的 Driver bean 构建。在公司基线里写一次，不用逐条目写；条目自己的 `driver` 可覆盖。 | 拼错 → 第一个继承它的条目启动失败。该键下写成 map → 启动报错。 |
| `addr` | string | "" | 直连模式:`fixedHostTransport` 把每个请求钉到该 host:port。仅在 `service-name` 未路由时使用(为空,或 mesh 模式下被忽略);与路由中的 `service-name` 同配的 `addr` 会被忽略并告警——家族统一规则(discovery.Addressing)。 | 都不配 → 快速失败 "one of addr or service-name is required"。 |
| `service-name` | string | "" | 发现模式:经指定后端解析的逻辑名——是寻址选择而非标签:只要设置(非 mesh 模式)就由它路由。只要设置了就同时是治理 service label。 | 都不配 → 快速失败;配了却解析不到 `discovery` → 在 `NewTransport` 发现臂快速失败(感知 mesh)。 |
| `oauth2` | string | "" | 按名引用 `oauth2.TokenSource` bean(`starter-oauth2-client` 每个 registration 导出一个,名为注册 id)。该实例的调用在最外层附上 Bearer token:每次调用取一次 token(到期由 token source 刷新),下面 transport 的每次重试都是完整的已认证请求。 | 名字未知 → 装配期报错并列出已注册的 token source(starter.go newRoute)。 |
| `discovery` | string | "" | 发现后端 bean 名(bean 名=标签，由 discovery starter 注册)。条目直接指名后端，没有家族级回退。`service-name` 路由时必填——即非 mesh 模式下设置了它(`NewTransport` 发现臂)。 | 缺失 → 快速失败。名字未知 → 装配期报错并列出已注册 bean(`DefaultDriver.CreateTransport` 从 `runtime.Directory` 解析)。 |
| `observability.level` | string | brief | executor 包裹层的访问日志开关:off / brief / detailed(observe/config.go:50)。 | brief 默认**开**——预期每次受保护调用一条日志。 |
| `observability.maxArgBytes` | int | 512 | 日志中参数截断长度。 | 大 body 被静默截断。 |
| `observability.skipOps` | []string | "" | 不记访问日志的操作名。 | |
| `tls.enabled` | bool | false | 打开该 entry 的 TLS 配置面。 | 不开则 https URL 也走系统默认(无自定义证书)。 |
| `tls.cert-file` / `tls.key-file` | string | "" | 呈交给对端的客户端证书对(mTLS)。只配其一 → 装配期加载错误。 | |
| `tls.ca-file` | string | "" | 校验对端的 PEM CA bundle;空 = 宿主机根证书集。 | bundle 坏/空 → 装配期报错。 |
| `tls.server-name` | string | "" | 校验对端证书时检查的名字——按 IP 拨号或经发现 label 时有用。 | 名字错 → 每请求 TLS 校验失败。 |
| `tls.insecure-skip-verify` | bool | false | 跳过对端校验(仅本地测试)。 | 生产打开 = 未认证 TLS。 |

**label 跟随路由 —— `service-name` 优先**:治理 service label 是
`label.ServiceLabel("http", ServiceName, Addr)` → 只要设置了 `service-name`(它就是路由
该条目的身份)就是 `http:<service-name>`,只有完全没有 service-name 的
entry 才回退 `http:<addr>`(transport.go `TransportConfig.service`)。因此按 `http:<service-name>`
配的 `spring.governance.client.resilience.services[].service` 不论哪条寻址臂服务该条目都始终匹配;
而按 `http:<addr>` 配的规则不会跟随条目——一旦加上 `service-name`,条目就以另一个身份路由了。
另:直连模式下熔断按 host:port 计——同一后端两种 `addr` 写法得到两个熔断器。

**不在这里**(`spring.http-client.*` 下没有):超时、重试、熔断、限流、故障注入。所有
策略是进程级 `spring.governance.*`(见 cloud/governance/controlplane/source 的 USAGE_CN.md)——
`spring.governance.client.resilience.<策略字段>`(rate-limit / burst / error-threshold / open-duration /
breaker-strategy / error-rate-threshold / min-requests / max-retries /
initial-interval / multiplier / max-interval / timeout),故障注入在
`spring.fault.client.*`。按 target 定策略 = 一条 `spring.governance.client.resilience.services[n]`,service 指向上面的 label。
该配置面详见 cloud/governance/controlplane/source 的 USAGE_CN.md。

`min-requests`:error-rate 熔断的最小样本数直接取自 governance rule,由 resilience 施加;未配置
即 resilience 自己的零值下限 1,低流量下单次失败就可能跳闸——下游是低流量时请显式配置。
consecutive 策略不使用该字段。
⚠ 重试会重发非幂等 POST(roundtripper 每次尝试回卷 body,
resilience/adapter_http.go:83-94)——相应约束 `max-retries`。

---

## 4. 验证与故障演练

均基于仓库 examples/load/(`cd starter/starter-http/client/examples/load/`)。

### 4.1 冒烟(四项结果自断言)

```bash
./check.sh
# 预期:direct OK / discovery+LB OK: round-robin hit map[backend-A:2 backend-B:2] /
#       trace propagation OK / resilience OK: breaker open on attempt N /
#       all declarative HTTP client checks passed
```

### 4.2 发现打散演练(请求落到所有实例)

```bash
go run . -manual &     # 两个健康后端在 :9471/:9472,static discovery
# 进程内 runTest 已打印:discovery+LB OK: round-robin hit map[backend-A:2 backend-B:2]
curl -s '127.0.0.1:9471/greet?name=x'; curl -s '127.0.0.1:9472/greet?name=x'  # 确认双活
kill %1
```

把 conf/{timeoutretry,breaker,ratelimit}.properties 里规则的 `balancer` 从 `round_robin` 换成 `least_conn`,或加第三个
endpoint,看打散变化——链路是整条重建的,不用重启;用真实发现
中心注销实例后,后端快照会丢掉它,链路不再选它(transport.go:180-212)。

### 4.3 熔断演练 ——打开、快速失败、恢复

`guarded` 路由指向 :9473 上恒返 500 的后端,配置 `spring.governance.client.resilience.error-threshold=2`、
`open-duration=30s`:

1. 跑 examples/load/:`./check.sh`。守卫客户端最初几次调用打网络失败;连续 2 次失败后熔断
   打开,输出 `resilience OK: breaker open on attempt N, fast-failed in <µs>`——错误为
   `resilience.ErrCircuitOpen`,微秒级返回(无网络往返)。
2. 用自己的 binary 做等价手工演练:杀掉后端、循环调用,观察错误从网络/500 错误变为
   `circuit open`;恢复后端后等 `open-duration`(30s)——half-open 试探成功、熔断闭合。
3. 观察跳变:快速失败的调用带
   `resilience.client.calls{status="error", resilience.error_type="circuit_open"}`,
   熔断打开就是这个序列的出现(`increase()` 即门禁拒绝次数)。不存在单独的熔断状态序列,
   调用结果就是唯一事实源。

### 4.4 故障注入(免重启)

fault 挂在同一治理 source 上;`spring.fault.client.*` 热加载(见同级 examples/governance 示例)。
在配置文件里翻转:

```properties
# NOTE: governance RULES go in conf/{timeoutretry,breaker,ratelimit}.properties, wired by the examples/governance/source.go (see cloud/governance/controlplane/source's USAGE).
spring.fault.client.rate=0.5
spring.fault.client.error=timeout    # 或 generic / reset
```

注入的故障流经 resilience executor **之内**(§2.2),因此重试会触发、熔断会计数、
`resilience.client.calls{outcome=timeout|error}` 会记录——演练验证的是整个栈,不只是注入器。

### 4.5 观测项

- 指标(starter-otel 的 prometheus exporter,如 `:9464/metrics`),由共享 observe 层
  (`cloud/governance/dataplane/outbound/observe`)发出:
  `http.client.operation.duration`、`http.client.attempt.duration`、
  `http.client.active_requests`,以及 `resilience.client.calls` 计数器。属性为
  `system="http"`、`service="http:greet-svc"`、`status` ∈ {ok, error},受保护介入时再加
  `resilience.error_type` ∈ {rate_limited, circuit_open, bulkhead_full, retry_exceeded,
  call_timeout, no_endpoints, connect_failed, resource_exhausted, context_canceled, unknown}。非门禁(未分类)失败率为
  `rate(resilience.client.calls{status="error", resilience.error_type="unknown"})`。
- 访问日志:observe 发射点每调用一行(失败 `Warn`;成功 `Info`,操作声明了静默成功时为
  `Debug`),tag `_app_resilience`(`cloud/observability/instrument` 注册的是
  `log.RegisterAppTag("resilience", "")`)。
- trace:内置的 otelhttp 层每请求一个 client span(命名遵循
  [otelhttp 语义](https://pkg.go.dev/go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp));
  observe 层不再另开 span。未装 OTel provider 时是静默 no-op。observability 示例会把它输出到
  stdout。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|----------|------|
| 请求报 `http-client: no transport for target "x"` | 没有 addr/service-name 等于客户端 `Target` 的配置项(错配在请求期而非装配期暴露——starter.go:188-195) | 补一条配置或修正 Target;必须精确匹配。 |
| 容器启动失败:"one of addr or service-name is required" / "service-name … is set without a discovery backend" | 前者绑定时的 `Validate()`(config.go);后者 `NewTransport` 发现臂 | 至少配一种寻址;非 mesh 模式下配了 service-name 就必须配 `discovery`。 |
| 一切正常但没有熔断/限流 | 没有治理规则匹配客户端的 label,或解析出的 `Default` 全零 | 配置一个治理规则源,并配上匹配该 label 的策略。 |
| 单次失败即熔断 | `breaker-strategy=error-rate` 且 `min-requests` 未配置 | 在 governance rule 里显式配 `min-requests`(如 5)或调高 `error-rate-threshold`;未配置时熔断可能在第一次失败就跳闸。 |
| addr ↔ service-name 切换后策略"失效" | ⚠ 路由身份变了,label 随之而变:设了 service-name 就是 `http:<service-name>`,只配 addr 的条目才是 `http:<addr>`(§3) | 切换时保留 service-name(单独增删 `addr` 不换 label);按 `http:<addr>` 配的规则要改 key 为 `http:<service-name>`。 |
| 告警 "addr is ignored for an entry with a service-name" | 同时配了 `addr` 和 `service-name` 且 mesh 模式关闭——由 service-name 路由(家族统一规则,discovery.Addressing) | 删掉残留的 `addr`;或删掉 `service-name` 改为直连 addr。 |
| 客户端无 trace / 指标 | 未 import starter-otel;otelhttp 与 meter 依赖 OTel globals | 空导入 starter-otel 并配 `spring.observability.*`。 |
| TLS/https 不通 | 该 entry 未设 `tls.enabled` | 打开 entry 的 `tls.*` 配置块(`ca-file`/`server-name`/...);它会在 otel base 下接入 TLS 配置过的 transport。 |
| 加入本 starter 后进程内其他 httpclt 使用方异常 | starter 替换了进程级 `httpclt.DoRequest`——所有 httpclt 调用都经它路由 | 确保进程内每个 httpclt Target 都对应一条配置路由。 |
| 同一后端两个实例拿到两个熔断器 | 直连模式按 `addr` 字面量计 key | 归一化地址,或改用发现模式统一 service-name。 |

---

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key 总数 | 15(路由 6 + observability 3 + tls 6) |
| 其中必填 | tag 层 0;"至少其一" + 条件性 discovery 由绑定时的 `Validate` 强制 |
| quickstart 前置外部依赖 | 0(发现模式才需要注册中心) |
| "注意/坑"条数 | 8 |

设计嫌疑清单(供裁决台账):

1. ~~README bean 面过时~~ —— 已修 2026-08-27:README(中/英)围绕进程级
   `httpclt.DoRequest` transport 重写;虚构的注入示例已删。
2. ~~虚构的 `resilience.*` key~~ —— 已修 2026-08-27:README/conf 注释改指 `spring.governance.*`。
3. ~~死 key `timeout`~~ —— 已修 2026-08-27:已从 Config 与 README 移除。
4. ~~熔断按尝试计数("开 resilience => 100% 失败/秒开")~~ —— 已修:executor 现在按逻辑
   Execute 只记录一次熔断结果(resilience/executor.go);限流器有意仍按尝试计费。
5. 静默全局接管 `httpclt.DoRequest`;未知 target 在请求期而非装配期失败。
6. ~~治理 label 随寻址模式静默变化~~ —— 已修 2026-08-28:只要设置 service-name,label 就是
   `http:<service-name>`;完全没有 service-name 才是 `http:<addr>`。
   2026-12-17:撤回"service-name 与 addr 同配作纯 label"这一形式——设置了 service-name 就一定路由
   (非 mesh 模式),同配的 addr 被忽略并告警,与其余所有客户端 family 一致(discovery.Addressing);
   label 的推导本身不变。
7. `min-requests` 与 error-rate 熔断 —— 2026-08-28:starter 对其服务把下限提到 5;2026-09-28:
   下限已删除。它正是装配器自己造 resilience executor、不走 manager 派发通道的唯一原因,导致
   熔断/限流状态按 client 分而非按 label 分,和其他 client starter 不一致。当初的报障(单次失败
   即跳闸)根因是熔断按每次重试 attempt 计数,resilience 已单独修掉;现在 `min-requests` 直接取自
   governance rule,starter 不再覆盖。
8. ~~孤立的 `ResilienceConfig` 注释~~ —— 已修 2026-08-27。
9. ~~完全没有 TLS key~~ —— 已修 2026-08-28:新增 `tls.*` 配置块(enabled/cert-file/key-file/
   ca-file/server-name/insecure-skip-verify),接入 otel base 之下克隆的 `http.Transport`;
   https 路由从此有了证书配置面。
