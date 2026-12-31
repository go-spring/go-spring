# starter-gateway 使用说明 — 参考手册

详细使用文档,概览见 [README_CN.md](README_CN.md)。以下行为声明全部对照源码
(`starter.go`、`server.go`、`compile.go`、`route.go`、`predicate.go`、`filter.go`、
`proxy.go`、`metrics.go`、`otel_tracing.go`)与可运行的 [examples/basic/](examples/basic/)
(`examples/basic/check.sh` 为自断言冒烟脚本)核对。Route/Predicate/Filter 模型参照
[Spring Cloud Gateway](https://docs.spring-cloud-spring-cloud-gateway/reference/) —
本文只写 Go-Spring 的增量。

**激活条件**：仅当配置 `spring.gateway.server.addr` 时才注册 `gateway.server` bean
(``gs.OnProperty("spring.gateway.server.addr")``)——该 key 即总开关。路由表与 metrics bean
无条件注册;health bean 默认注册,可用 `spring.gateway.health=false` 关掉。不配 server key
时路由照样绑定但永远不会对外服务。

---

## 1. 完整工程示例

一个贴近真实的网关:两套路由(path+method 断言、header 注入、前缀剥离)、健康探针、
指标、tracing 与限流。文件树:

```
demo/
├── go.mod
├── main.go
└── conf/
    └── app.properties
```

**go.mod**(关键依赖):

```
require (
    go-spring.org/spring            v1.3.x
    go-spring.org/starter-gateway   latest
    go-spring.org/starter-actuator  latest   // 可选:探针 + 管理端口
    go-spring.org/starter-otel      latest   // 可选:真实 trace 导出
)
```

**main.go** —— 网关的全部对外面;路由是纯配置:

```go
package main

import (
	_ "demo/conf" // 通过 gs 配置或 -D 标志;普通 properties 亦可

	"go-spring.org/spring/gs"
	_ "go-spring.org/starter-actuator"
	_ "go-spring.org/starter-gateway"
	_ "go-spring.org/starter-otel"
)

func main() { gs.Run() }
```

没有必需的应用 bean:空导入 starter-gateway 加配置即是一个能工作的网关([examples/basic/](examples/basic/)
正是如此)。应用代码只通过 §3.3 的扩展点进入。

**conf/app.properties** —— 上面用到的完整注释配置:

```properties
# --- 网关监听端口(激活 key;端口冲突启动即失败)--------------------------------
spring.gateway.server.addr=:9440

# --- 路由表(可经任意支持刷新的配置源热更新)------------------------------------
# 路由 "orders":/api/orders/** -> 剥掉 /api 前缀、盖 X-From 章、转发。
spring.gateway.routes.orders.predicates.path=/api/orders/**
spring.gateway.routes.orders.predicates.methods=GET,POST
spring.gateway.routes.orders.filters=stripPrefix(1),addRequestHeader(X-From,gw),requestId()
spring.gateway.routes.orders.upstream.target=http://127.0.0.1:19000

# 路由 "users":仅 POST、按客户端 IP 限流 50 rps、要求带 header。
spring.gateway.routes.users.predicates.path=/api/users/**
spring.gateway.routes.users.predicates.methods=POST
spring.gateway.routes.users.predicates.headers=X-Client-Id:demo
spring.gateway.routes.users.filters=rateLimit(rate=50,key=ip)
spring.gateway.routes.users.upstream.target=http://127.0.0.1:19000

# --- resilience:仅作名字注册表;策略值来自治理规则文档 -------------------------
spring.gateway.resilience.orders=

# --- 可观测 ---------------------------------------------------------------------
spring.gateway.tracing.enabled=true     # 默认即开;span 需 starter-otel

spring.actuator.addr=:9370
spring.observability.service-name=demo-gateway
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
```

**验证**(任选一个 `:19000` 上的 HTTP 上游,如 `python3 -m http.server 19000`,或
examples/basic/main.go 的进程内后端):

```bash
go run .
curl -i :9440/api/orders/42                 # 200;上游收到 /orders/42、X-From: gw
curl -i :9440/api/users/1 -X POST           # 超过 50 rps/客户端 IP 后 429
curl -i :9440/nope                           # 404 Not Found(网关自身返回)
curl -s :9370/metrics | grep gateway_requests           # starter-otel 的 exporter
curl -i :9370/healthz                        # 路由表编译成功后 gateway 指示器 UP
```

前置依赖:直连 `http(s)://` 目标无需任何外部系统。`lb://` 路由另需 discovery 后端
(starter-discovery-nacos 等);跨实例 `rateLimit` 需共享计数器存储
(starter-ratelimit-redis);tracing 需 OTel collector(见 example-otel/conf)。

---

## 2. 装配与时序

### 2.1 Bean 生命周期

```
import starter-gateway
  ├─ gs.Provide(newMetrics)                                   // 共享计数器
  ├─ gs.Provide(newRouteTable).Destroy(RouteTable.Destroy)    // 编译后的路由表
  ├─ gs.Provide(newGatewayServer).Name("gateway.server")
  │      .As[gs.Server]()
  │      .Condition(gs.OnProperty("spring.gateway.server.addr"))
  └─ gs.Provide(newGatewayHealth).As[health.Indicator]()    // "gateway"
       .Condition(gs.OnProperty("spring.gateway.health")
                    .HavingValue("true").MatchIfMissing())       // 默认开
       (指标走 OTel;由 starter-otel 的 exporter 在 /metrics 上暴露)
        │
gs.Run()
  ├─ 配置绑定:${spring.gateway} → gatewayConfig(routes 走 gs.Dync、resilience map、
  │            discovery 名、tracing 开关)
  ├─ 字段注入到路由表 bean:Wrappers map[string]FilterWrapper
  │            (autowire "?",compile.go:78)——bean 型 filter 在此解析
  ├─ RouteTable.Init:
  │    1. tbl.warmup() —— 首次编译;初始配置错误直接启动失败
  ├─ GatewayServer.Run(server.go:71),仅当配置了 spring.gateway.server.addr:
  │    1. Cfg.TLS.BuildServer() —— 证书文件坏启动失败
  │    2. net.Listen —— 端口冲突启动失败
  │    3. <-sig.TriggerAndWait() —— 应用就绪后才开始对外服务
  ├─ 就绪:health 翻 UP(路由表已编译,metrics.go:175-187)
  └─ SIGTERM:Stop → http.Server.Shutdown 排空在途请求
```

设计理由(源码注释):编译从构造期推迟到路由表的 `Init`,是因为 `Wrappers` 在构造之后才被
字段注入(compile.go:88-92);server "先 listen、就绪后再 serve",对齐框架的优雅排空编排
(server.go:44-46)。

### 2.2 路由编译管线 —— 每路由精确顺序(compile.go:221-263)

按 **priority 降序、同优先级按 id 升序**逐路由处理(compile.go —— 匹配顺序确定;
`priority` 是可选的每路由 key,不配则保持历史上的 id 排序默认):

1. **Predicate 编译**(`buildPredicates`,predicate.go:29)——每个非空字面量变成一个
   `Predicate`;`headers`/`queries` 键值对畸形或 `after` 非 RFC3339 返回 parse error
   → 该路由编译失败。
2. **Upstream 解析**(`parseUpstream`,compile.go:377)——`lb://svc` 变成 discovery 支撑的
   `Upstream`;其余必须能解析为 `http(s)://host`,否则报错。
3. **Executor 解析**(compile.go:232)——非空 `resilience.policy` 必须指向
   `spring.gateway.resilience` 下的某个 key;未知名字报错。Executor 来自注入的
   `*resilience.Manager`:`mgr.ExecutorFor("gateway:<name>", "gateway:<name>")`——策略值全部归治理中心
   所有并可热更;治理未开时得到透明的 no-op executor。
4. **代理 handler**(`newProxyHandler`,proxy.go:159)——见 §2.3。
5. **Filter DSL 解析**(`buildFilters` → `splitFilters`,compile.go:268-373)——只在括号
   深度 0 处按逗号切分;未知 filter 名、参数错误、或 `jwt-auth`/`lua` 引用的 bean 名不在
   `Wrappers` 里都会报错。
6. **链组装**(compile.go:253-260)——filter 按声明顺序由外向内包住 proxy,再套
   `instrument`(路由 id 写入 context + metrics),启用时最后套 tracing span 包装。

任一阶段出错只会让该路由编译失败:它保留上一次编译成功的版本(如果有),其他路由不受影响(见 §4.3)。

### 2.3 一次代理请求逐层走读

路由 `orders`(filters 为 `stripPrefix(1),addRequestHeader,requestId`)上的
`GET /api/orders/42`:

1. **Match** —— `GatewayServer.ServeHTTP`(server.go:60)按 priority→id 顺序遍历路由;第一个断言
   全部接受的路由胜出(`Route.match`,route.go:78 —— AND 组合)。无匹配 → 网关自身返回
   `404 Not Found`,绝不联系上游。
2. **Tracing 包装** —— 提取入站 trace context,开 server span `gateway orders` 与子
   client span `proxy orders`,并向出站 header 注入 context(otel_tracing.go:38-79)。
   无 starter-otel 时空操作。
3. **instrument** —— in-flight gauge +1,路由 id 写入请求 context(metrics.go:86)。
4. **Filters,由外向内** —— `stripPrefix(1)` 把路径改写为 `/orders/42`;
   `addRequestHeader` 设置 `X-From: gw`;`requestId` 在缺失时生成 `X-Request-Id`。
5. **代理 handler**(proxy.go:184)——目标在这里选一次而不是在 Director 里,因此选点
   失败(`lb://` 后无存活实例)是干净的 `503` 而不是向空 host 拨号。直连 upstream 的
   目标就是固定的路由 URL。
6. **转发** —— `httputil.ReverseProxy`,Transport 是 `http.DefaultTransport` 的克隆再包
   `resilience.NewRoundTripper`(proxy.go:165-166):重试/熔断作用于转发这一跳;resilience
   重试复用同一目标。Director 应用选定的 scheme/host(且当 `preserveHostHeader` 标记过
   context 时保留入站 Host)。
7. **响应** —— status 由 `statusWriter` 捕获;转发的 5xx 会以失败上报负载均衡 done
   回调(outlier 统计,proxy.go:194-198);传输层错误渲染为 `502 Bad Gateway`
   (proxy.go:178-181)。回程记录状态码分类计数并关闭两个 span。

---

## 3. 逐 key 行为参考

### 3.1 顶层 —— `spring.gateway.*`

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|-------------|----------|
| `routes` | map `id→RouteRaw` | 空 | **可热更新**(`gs.Dync`,compile.go:52)。每个 `<id>` 是一条路由;id 是 map key,唯一性由结构保证。 | 空 → 网关对一切请求 404(表编译为 0 条路由,仍算 UP)。 |
| `resilience` | map 名→(忽略) | 空 | **仅名字注册表**:key 是路由可引用的 executor 名;value 是空结构体——策略值在治理规则文档(`spring.governance.*`)下、按 `gateway:<name>` 键控(route.go:114-128)。 | `resilience.<name>.*` 下的子 key 被绑定器静默忽略(遗留兼容)。 |
| `discovery` | string | "" | `lb://` 路由未配 `upstream.discovery` 时的默认后端。⚠ 两者都缺 → 编译错误(proxy.go:98)。 | 路由编译失败(启动报错 / 热编辑保留该路由旧版本)。 |
| `tracing.enabled` | bool | true | 每个匹配请求包一层 gateway server+client span。 | 需 starter-otel 才真实导出;否则静默空操作。 |
| `health` | bool | true | 贡献 `gateway` 这个 `health.Indicator`（以属性条件实现,非 Config 字段——`gs.OnProperty("spring.gateway.health").HavingValue("true").MatchIfMissing()`）。 | `false` → 网关不出现在 `/readiness`;路由表编译失败将无从上报。 |

### 3.2 每路由 —— `spring.gateway.routes.<id>.*`

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|-------------|----------|
| `predicates.path` | string | "" | ant 风格:`*` 匹配单段(段内亦可,`v*`→`v1`),`**` 匹配任意段;`/api/**` 匹配前缀及其下所有路径(predicate.go:65-225)。 | 一个断言都不配 → catch-all 路由。 |
| `predicates.methods` | string | "" | 逗号列表,大小写不敏感(`GET,POST`)。 | |
| `predicates.host` | string | "" | 精确 host,或 `*.suffix`(也匹配裸 `suffix`);剥掉端口。 | |
| `predicates.headers` | string | "" | `K:V;K2:V2` —— **全部**键值须精确匹配。畸形对(缺分隔符)→ parse error。 | 编译期报错。 |
| `predicates.queries` | string | "" | `k=v;k2=v2` —— 全部须精确匹配。 | 同上。 |
| `predicates.after` | string | "" | RFC3339;仅该时刻及之后匹配。非 RFC3339 → parse error。 | 同上。 |
| `priority` | int | 0 | 匹配顺序:priority 大的先被检查;并列(含全不配)回落到 id 升序——历史默认。随路由一起热更新。 | 重叠路径解析到 priority 更大(其次 id 更小)的路由;配了 priority 后改名 id 不再改变优先级。 |
| `filters` | string | "" | filter DSL,见 §3.3;按声明顺序由外向内生效。 | 编译期(而非绑定期)报错。 |
| `upstream.target` | string | — | **事实必填**:`lb://<service>` 或 `http(s)://host[:port]`。缺失/畸形 → `parseError`(compile.go:379-392)。 | 路由编译失败。 |
| *(已移除)* | — | — | `upstream.balancer` 迁到治理:命中 `gateway:<route-id>` 的规则的 `spring.governance.client.loadbalance.services[N].balancer`。策略名未知会被忽略(沿用当前策略),不会让 reload 失败。 | 链路在 push 时整条重建换策略,不需要重载路由表。 |
| `upstream.discovery` | string | "" | 覆盖顶层 `discovery` 的每路由后端。 | |
| *(已移除)* | — | — | `upstream.suspend-threshold` / `upstream.suspend-for` 迁到治理:`spring.governance.client.loadbalance.services[N].request-failures` / `.suspend-for`,`suspend-for` 留空回落 tracker 的 5s 默认。 | 僵尸实例(活着但持续失败)在冷却期内不再收流量,不再周期性产出 502。 |
| `resilience.policy` | string | "" | 必须指向已存在的 `spring.gateway.resilience.<name>` key。⚠ 耦合:未知名字 → `unknown resilience policy` 编译错误(compile.go:236)。 | 启动失败 / 热编辑保留该路由旧版本。 |

⚠ **优先级耦合**:没有任何路由配 `priority` 时,匹配顺序按路由 id 排序(compile.go)。
改 id 会改变优先级;重叠路径解析到字典序靠前的 id。配 `priority` 可让优先级显式化、
与 id 无关。

### 3.3 Filter DSL 参考(解析器:compile.go:309-373)

一条逗号分隔的字符串;括号内逗号是参数分隔符——切分只发生在括号深度 0,因此
`addRequestHeader(X-From,gw)` 完整保留。`name(a,b)` 的参数会做 trim。参数值不能包含
`,`、`(`、`)`——DSL 刻意**不提供转义语法**;这类值在路由编译期报错,错误信息会指出
替代方案:用 `${...}` 配置占位符在绑定期解析取值,或把值放进经 `RegisterFilter` 注册的
自定义 filter。内置注册(filter.go:73-86):

| Filter | 参数 | 行为 |
|--------|------|------|
| `stripPrefix(n)` | n ≥ 0 | 剥掉前 n 段路径(`/api/orders/42` →n=1→ `/orders/42`);n 超深 → `/`。 |
| `prefixPath(p)` | 前缀 | 前置 `p`(斜杠归一)。 |
| `addRequestHeader(k,v)` / `setRequestHeader(k,v)` / `removeRequestHeader(k)` | 2 / 2 / 1 | 转发前对请求 header Add/Set/Del。 |
| `addResponseHeader(k,v)` / `setResponseHeader(k,v)` / `removeResponseHeader(k)` | 2 / 2 / 1 | 对响应 header 同样操作(proxy 写出前生效)。 |
| `rewriteHost(h)` | host | 覆写出站 Host。 |
| `preserveHostHeader()` | — | 保留入站 Host 而非上游的;设置 Director 认领的标记(proxy.go:174)。 |
| `requestId([header])` | 可选 | 确保存在 `X-Request-Id`(或指定 header);缺失时生成随机 128-bit hex。 |
| `rateLimit(k=v,…)` | 见说明 | `rate`(req/s,**必填** >0)、`burst`、`limiter`(默认 `token-bucket` / `sliding-window` / `redis:token-bucket`)、`window`、`max-wait`、`key`(默认 `route` / `ip`)。超限 → `429 Too Many Requests`;计数器存储出错时 **fail open** 并打 Warn 日志。 |

bean 型 token(从注入的 `Wrappers` map 解析,不走注册表):

| Token | 行为 |
|-------|------|
| `jwt-auth(beanName)` | 同名 `FilterWrapper` bean 优先(调其 `Wrap`);否则按名查 `security.TokenValidator` bean,由网关包上必选的 Bearer 认证(缺失 → 401 裸 challenge;被拒 → 401 `invalid_token`;已验证身份挂到网关侧 context)。恰好一个非空参数。未知名字 → 编译错误并列出两种可接受形态。 |
| `lua(beanName)` | 同一接缝,接 `luafilter.New(script)` 构建的 `luafilter.Filter`(本模块里的纯库)。 |

扩展点:

- `gateway.RegisterFilter(name, factory)` —— 自包含工厂的全局注册表;空名 / nil / 重名
  panic(filter.go:51-64)。
- `gateway.FilterWrapper` —— 任意实现 `Wrap(next http.Handler) http.Handler` 的 bean 以该
  类型导出,DSL 中按 bean 名引用。

### 3.4 服务端 —— `spring.gateway.server.*`

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|-------------|----------|
| `addr` | string | — | **激活 key**(starter.go:52);端口冲突在 `net.Listen` 失败(server.go:92)。 | 缺失 → 路由绑定但无人服务;无任何告警。 |
| `tls.enabled` | bool | false | 启用 TLS 监听。 | |
| `tls.cert-file` / `tls.key-file` | string | "" | 服务端证书;经 `security.BuildServer` 构建——文件缺失/不可读启动失败。 | |
| `tls.ca-file` | string | "" | **mTLS 开关**:出现即 `RequireAndVerifyClientCert`(server.go:69-75)。⚠ 与 echo starter 不同,这里 mTLS 是接通的。 | |
| `tls.server-name` / `tls.insecure-skip-verify` | string/bool | — | 共享 security 结构的客户端侧 key —— 在服务端**绑定了但无效**。 | 静默空操作。 |

---

## 4. 验证与故障演练

以下演练均假定 §1 工程以 `go run .` 运行、`:19000` 有上游(`python3 -m http.server 19000`
或任意 HTTP server)。

### 4.1 路由、断言、filter

```bash
curl -i :9440/api/orders/42            # 200,上游日志显示 GET /orders/42
curl -i :9440/api/orders/42 -X POST    # 仍 200(methods=GET,POST)
curl -i :9440/api/users/1 -X POST      # 带 header 才 200:
curl -i -H 'X-Client-Id: demo' :9440/api/users/1 -X POST
curl -i :9440/nope                     # 404 Not Found —— 无路由匹配
```

### 4.2 热更新路由(免重启)

`spring.gateway.routes` 是 `gs.Dync` 字段(compile.go):任何支持刷新的配置源
(starter-config-file 卷 watch、starter-config-nacos……)换掉 map 后,每条路由在请求走到它时
各自应用:用原始 `RouteRaw` 值和上次编译它的值比较,只重新编译变了的那条,不重建整张表。

1. 向在线配置源新增路由:`spring.gateway.routes.ping.predicates.path=/ping/**` +
   `spring.gateway.routes.ping.upstream.target=http://127.0.0.1:19000`。
2. 触发该源的刷新(文件 watcher mtime / nacos 推送)。无重启,成功时也无日志——新路由
   在请求走到它时编译:`curl -i :9440/ping/anything` → 上游返回 200。
3. 修改现有路由(如 `stripPrefix(1)` 改 `stripPrefix(2)`)再刷新——上游收到的路径相应变化。

注意:没有刷新源的静态 `app.properties` 永远不会换 map——热更新必须搭配动态配置 starter。

### 4.3 编译出错保留旧路由

注入一条坏路由(parse error),如 `filters=stripPrefix(abc)`、
`upstream.target=ftp://x` 或 `resilience.policy=nonexistent`:

1. 坏路由之前编译成功的版本(如果有)继续服务:`curl -i :9440/api/orders/42` → 依旧 200。
2. 从未编译成功过的坏路由在匹配时被跳过(请求落到后续路由;没有路由匹配才 404)。
3. 其他路由各自照常生效——一条坏路由不会挡住其他路由。
4. 错误高声暴露 —— grep 应用日志:
   `grep 'route compile failed'`(Error 级,tag AppDef;有旧版本时文案 `keeping previous route`,
   否则 `route unavailable`)。
5. 指标递增,每份新的坏原始值计一次:
   `curl -s :9370/metrics | grep gateway_route_reload_errors` → 1。
6. 失败的原始值会记在这条路由上,同一份坏编辑不会每请求重试;修好配置再刷新,下次用到即
   正常重编译。

对比:启动时的**首次**编译在 `RouteTable.Init` 里校验全部初始路由并让整个应用启动失败——
只有启动后的编辑才保留该路由的旧版本。

### 4.4 限流演练

```bash
for i in $(seq 1 100); do curl -s -o /dev/null -w '%{http_code}\n' -X POST :9440/api/users/1 -H 'X-Client-Id: demo'; done | sort | uniq -c
# rate=50 时:200 与 429 混合;换第二个源 IP 预算独立(key=ip)
```

### 4.5 可观测

- 指标(OTel instrument,metrics.go:96-124;配了 starter-otel 时出现在 actuator 的
  `GET /metrics` 上,或 `spring.observability.metrics.port` 指定的端口):
  `gateway.requests{gateway.route="orders",status="ok",http.response.status_code="200"}`、
  `gateway.active_requests`、`gateway.route_reload_errors`。网关自身不提供指标端点 ——
  要抓取端口就配 exporter。
- 访问日志:每个被代理的请求一行,走 `gateway`/`access` tag。
- Span:服务端 span `gateway <route>` 与客户端 span `proxy <route>`,属性
  `http.request.method`、`url.path`、`gateway.route`,结束时再加
  `http.response.status_code` 与 `status`。
- 健康:`curl :9370/healthz` —— `gateway` 指示器在 warmup 校验完初始路由后 UP。
  `lb://` 路由无存活实例、或某条路由热编辑编译失败时仍 UP —— 这些是每路由的局部问题
  (503 + Warn 日志),不是整个网关的失败。
- trace(配 starter-otel):server span `gateway <routeId>`(带 `gateway.route` 属性)+
  子 client span `proxy <routeId>`;5xx 会把 client span 标为 Error。可在 tracing 后端按
  路由 id 过滤。

### 4.6 上游故障演练

停掉上游 → 每个请求得 `502 Bad Gateway`(proxy.go:180),伴随 Warn 日志
`route %q upstream error`。`lb://` 路由无存活实例 → `503 Service Unavailable`
("no upstream",proxy.go:187-189)。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|----------|------|
| 网关不监听 | 缺 `spring.gateway.server.addr` | 配上——它是激活 key。只配路由不配它现在会在启动时打 WARN 点名孤儿路由(RouteTable.Init,compile.go)——这些路由不会被服务。 |
| 启动失败 `route %q: gateway: invalid …` | 初始路由表有 parse error(predicate/upstream/filter) | 修字面量;首次编译(`RouteTable.Init`)按设计即致命。 |
| 日志出现 `route compile failed, keeping previous route` / `route unavailable` | 热编辑坏了;该路由保留上一次编译成功的版本(如果有),其他路由不受影响 | 修字面量再刷新;观察 `gateway.route_reload_errors`。 |
| 永远 404 | 没有路由断言能匹配(path 拼写错、methods/host/headers 断言拒绝) | 记住按 priority→id 顺序取首个匹配;id 靠后的更具体路由赢不了靠前的重叠路由——配 `priority` 可覆盖。 |
| `unknown resilience policy` | `resilience.policy` 指向的名字不在 `spring.gateway.resilience` 下 | 把名字加为(无值的)key;策略值来自治理规则文档(`spring.governance.*`)、服务标签 `gateway:<name>`。 |
| 遗留 `resilience.<name>.max-retries` 等不生效 | 设计如此——value 是空结构体;绑定器忽略子 key(route.go:121-128) | 把策略迁到治理中心,服务标签 `gateway:<name>`。 |
| `no FilterWrapper bean named …`(`lua`)/ `no bean named … for jwt-auth` | 引用的名字既不是导出为 `gateway.FilterWrapper` 的 bean,也不是 `security.TokenValidator` bean | `lua`:用 `.As[gateway.FilterWrapper]()` 导出;`jwt-auth`:写某个 validator 的条目名(bean 注入发生在 warmup 之前)。 |
| `lb:// upstream requires in-process discovery … mesh mode` | 进程处于 mesh 模式时的 lb 路由 | 改用 `http(s)://host:port` upstream 指向服务的稳定地址；发现+LB 归 sidecar (proxy.go:101)。 |
| 莫名 429 / 限流不跨实例 | `rateLimit` key 默认按路由 id,内存计数器存储按副本计数 | 按客户端用 `key=ip`;跨实例预算需起一个贡献共享计数器存储的 starter(`starter-ratelimit-redis`)。 |
| 上游收到错误 path/Host | stripPrefix 段数不对;Host 默认被改写 | 调 `stripPrefix(n)`;加 `preserveHostHeader()` 或 `rewriteHost(h)`。 |
| `tracing.enabled=true` 却没有 trace | 未导入 starter-otel | 加上;否则 OTel 全局是静默空操作。 |

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key 总数(生效) | 23(顶层 5 + 路由 12 + server 2 + tls 生效 4;tls 死 key 2) |
| 其中必填 | 2(`server.addr`、`upstream.target`) |
| quickstart 前置外部依赖 | 0(discovery/redis/collector 可选) |
| "注意/坑"条数 | 7 |

设计嫌疑清单(待设计裁决):

1. ~~17 个遗留策略 key 能绑定但从不读取~~ —— 已演进:`policyRaw` 现为空结构体
   (route.go:128),遗留子 key 连绑定都不再发生(被静默忽略)。残留风险:迁移旧配置的
   用户得不到任何"策略已迁往治理规则文档"的反馈。
2. ~~filter DSL 是字符串语法——`,`/`()` 无法转义~~——已按设计裁决(2026-08-28):不加
   转义语法;含 `,`/`(`/`)` 的值在路由编译期被拒,错误信息指向 `${...}` 占位符 /
   `RegisterFilter` 自定义 filter 替代方案。
3. ~~只配路由不配 `spring.gateway.server.addr` 时静默无行为~~——已修(2026-08-28):
   `RouteTable.Init` 启动时打 WARN 点名孤儿路由。
4. ~~example-otel 过期 tracing key~~——已修(2026-08-27)。另发现主 examples/basic/ 的冒烟在
   `gs.Run()` 之前执行(server 未起)——也改为后台 gs.Runner,已修。
5. ~~路由优先级隐式由 id 排序决定——没有显式 order key~~——已修(2026-08-28):新增
   可选每路由 `priority` key,大者优先,并列回落 id 排序。
6. ~~`schema.json` 是空壳;example-otel 只有配置没有 main.go~~——已修(2026-08-28):
   schema.json 已覆盖真实配置面;example-otel/main.go 已补齐可运行。
7. `tls.server-name` / `tls.insecure-skip-verify` 是共享 security 结构的客户端侧 key——
   在服务端绑定但无效(与其他 starter 同款模式)。
