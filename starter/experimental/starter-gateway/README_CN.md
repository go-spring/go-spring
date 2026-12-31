# starter-gateway

[English](README.md) | [中文](README_CN.md)

`starter-gateway` 是一个独立的 API 网关，运行在自己的监听端口上（默认 `:9440`），
与业务应用同进程共存。它将 Spring Cloud Gateway 的 **Route / Predicate / Filter**
模型带入 Go-Spring，但用 Go 的惯用法而非运行时 DSL 表达：断言就是一个
`func(*http.Request) bool`，过滤器就是一个 `func(next http.Handler) http.Handler`，
路由即普通的函数组合。

路由完全通过 `spring.gateway.routes.<id>` 配置声明，并且**支持热更新**——任何标准的
配置刷新（`starter-config-file` 卷监听、`starter-config-nacos` 等）都会重新绑定路由，
无需任何网关专属机制。每条路由在请求走到它、且原始值变了时才重新编译；编译失败的路由
保留上一次编译成功的版本（如果有），其他路由不受影响，因此一次错误的改动绝不会让网关宕机。

上游分为**直连**（`http(s)://host:port`）与**服务发现**（`lb://<service>`）两类，后者复用
`cloud/discovery` + `cloud/governance/dataplane/outbound/loadbalance`。转发经由 `cloud/governance/dataplane/outbound/resilience` 完成重试／熔断／
限流。网关自身的指标是 OTel instrument（`gateway.requests`、`gateway.active_requests`、
`gateway.route_reload_errors`），因此走应用配置的那条管道 —— starter-otel 的 Prometheus
exporter 会把它们和其他组件一起暴露在 actuator 的 `/metrics` 上。

## 安装

```bash
go get go-spring.org/starter-gateway
```

## 快速开始

### 1. 导入 `starter-gateway` 包

路由是纯配置，无需任何应用 bean，匿名导入即可。参考 [main.go](examples/basic/main.go)。

```go
import _ "go-spring.org/starter-gateway"
```

### 2. 在配置中声明路由

在项目的[配置文件](examples/basic/conf/app.properties)中添加路由配置。每条路由包含一个 id、
一组断言、可选的过滤器链，以及一个上游目标：

```properties
spring.gateway.server.addr=:9440

spring.gateway.routes.api.predicates.path=/api/**
spring.gateway.routes.api.filters=stripPrefix(1),addRequestHeader(X-From,gw)
spring.gateway.routes.api.upstream.target=http://127.0.0.1:19000
```

### 3. 运行

网关以 `gs.Server` 形态在其监听端口启动。请求 `http://127.0.0.1:9440/api/echo` 会被
`api` 路由匹配，剥掉 `/api` 前缀，注入 `X-From: gw` 头，再转发给上游。未匹配的路径由网关
自身返回 `404`。

## 断言（Predicates）

一条路由上的所有断言以逻辑**与**组合；没有断言的路由即 catch-all。声明于
`spring.gateway.routes.<id>.predicates.*`：

| 键 | 含义 | 示例 |
| --- | --- | --- |
| `path` | ant 风格路径模式（`*` 单段，`**` 任意） | `/api/orders/**` |
| `methods` | 逗号分隔的 HTTP 方法列表 | `GET,POST` |
| `host` | 精确 host 或 `*.suffix` 通配 | `*.examples/basic/.com` |
| `headers` | `K:V;K2:V2`，全部必须满足 | `X-Env:prod` |
| `queries` | `k=v;k2=v2`，全部必须满足 | `version=2` |
| `after` | RFC3339 时间，仅在此之后匹配 | `2026-01-01T00:00:00Z` |

## 过滤器（Filters）

过滤器按声明顺序由外向内包裹代理处理器，列于
`spring.gateway.routes.<id>.filters`，形如 `name(args...)`：

| 过滤器 | 作用 |
| --- | --- |
| `stripPrefix(n)` | 去掉前 `n` 个路径段 |
| `prefixPath(p)` | 追加固定路径前缀 |
| `addRequestHeader(k,v)` / `setRequestHeader(k,v)` / `removeRequestHeader(k)` | 修改请求头 |
| `addResponseHeader(k,v)` / `setResponseHeader(k,v)` / `removeResponseHeader(k)` | 修改响应头 |
| `rewriteHost(h)` | 覆盖发往上游的 Host 头 |
| `preserveHostHeader` | 保留入站 Host 而非替换为上游 Host |
| `requestId([header])` | 确保存在 `X-Request-Id`（或指定头） |
| `rateLimit(rate=..,burst=..,...)` | 经 resilience executor 限流 |
| `jwt-auth(<bean>)` | 用名为 `<bean>` 的 `security.TokenValidator` bean 做 Bearer 认证（401 带 RFC 6750 challenge）；同名 `FilterWrapper` 优先 |
| `lua(<bean>)` | 委派给 bean 形态的 `FilterWrapper`（见下） |

用 `StarterGateway.RegisterFilter(name, factory)` 注册自定义过滤器。

## 上游与负载均衡

* **直连**：`upstream.target=http://host:port` 直接转发到该地址。
* **服务发现**：`upstream.target=lb://<service>` 经 `cloud/discovery` 解析活跃实例，
  由 `cloud/governance/dataplane/outbound/loadbalance` 选择其一。可用 `upstream.discovery`（后端名）指定该路由的发现后端，
  或用 `spring.gateway.discovery` 设置网关级默认。
* **策略与停牌在治理规则里**：负载均衡策略（`balancer`）与离群停牌
  （`request-failures` / `suspend-for`）不是 route 的 key，而是命中
  `gateway:<route-id>` 的治理规则，push 时**整条重建**该路由的选择链路——连续失败的实例被
  停牌冷却，期满后经半开试探放回，无需重载路由表。

## 韧性（Resilience）

`spring.gateway.resilience.<name>` 下的命名策略与 `resilience.Policy` 一一对应（限流速率、
突发、错误阈值、熔断打开时长、最大并发、重试次数、超时）。路由通过
`resilience.policy=<name>` 引用；引用同一策略的路由共享熔断／限流状态。

## 可观测

* 网关的指标与其他组件一样走 OTel 管道：`gateway.requests`（按 `gateway.route`、`status`、
  `http.response.status_code`）、`gateway.active_requests`、`gateway.route_reload_errors`。
  配了 starter-otel 时由它的 Prometheus exporter 暴露在 actuator 的 `/metrics` 上；
  网关自己不再保留任何端点。
* 每个被代理的请求一行访问日志（`gateway.route`、`status`、`http.request.method`、
  `url.path`、`http.response.status_code`、`duration_ms`）。
* `luafilter` 的日志——过滤器创建与 Lua `print` 输出——使用 tag `_app_lua_filter`，
  可用 `logger.<name>.tag=_app_lua_filter` 单独调整。
* 名为 `gateway` 的 `health.Indicator` 只要路由表已加载即报告 UP（除非 `spring.gateway.health=false`）。

## 核心特性

[main.go](examples/basic/main.go) 演示并断言：

* **路由 + 断言匹配** —— `/api/**` 被正确路由，未匹配路径干净地返回 `404`，不接触任何上游。
* **过滤器链** —— 在上游看到请求之前剥掉 `/api` 前缀并注入 `X-From` 头。

## 高级特性

* **热更新** —— 路由通过 `gs.Dync` map 绑定；每条路由在请求走到它、且原始值变了时才重新
  编译。编译失败的路由保留上一次编译成功的版本（如果有），其他路由不受影响。
* **TLS / mTLS** —— 设置 `spring.gateway.server.tls.enabled=true` 并配 `cert-file`/`key-file`；
  再加 `ca-file` 即开启双向 TLS（客户端必须出示证书）。
* **优雅停机** —— 网关是 `gs.Server`，因此提前监听（端口冲突在启动即失败）、就绪后才对外
  服务、停机时排空在途请求。
* **bean 形态过滤器** —— `jwt-auth(<bean>)` 按名解析进程里的 `security.TokenValidator`
  bean（`starter-oauth2-resourceserver`、`starter-luohua` 贡献的那种），网关自己用共享的
  security 原语（`ParseBearerToken` / `WithAuthentication` / `BearerChallenge`）把 Bearer
  认证包在它外面，无需任何 starter 导出 `gateway.FilterWrapper`；同名 `FilterWrapper` 存在时
  优先使用。`lua(<bean>)` 解析导出为 `gateway.FilterWrapper` 的 bean（单方法 `Wrap(next)`
  缝隙）。两者都与被接入的模块零耦合。
* **Lua 过滤器** —— `starter-gateway/luafilter` 是一个纯库，把 Lua 脚本当作 HTTP 中间件
  运行。应用用 `luafilter.New(script)` 构建一个，导出为路由 `lua(<bean>)` 引用的
  `FilterWrapper` bean，并通过 bean 的 `Destroy` 关闭它；[示例](examples/basic/main.go)
  的 `admin` 路由就是这样防护的。

## 设计说明

* **路由在路由表 bean 的 `Init` 里编译（字段注入之后）。** `FilterWrapper` map
  在构造之后才有值，因此编译等到 bean 的 `Init` 钩子（字段注入后、server 启动前）；
  坏路由在那里就让启动失败，与是否配置 `spring.gateway.server.addr` 无关。
* **路由 map 的默认值必须为空。** 写 `${routes:=}`，**不要**写 `${routes:={}}`
  ——bind 层会拒绝非空 map 默认值。
* **`lb://` 复用共享的客户端栈。** 服务发现与负载均衡来自 `cloud/discovery` +
  `cloud/governance/dataplane/outbound/loadbalance`，因此 mesh 模式在其中集中退化，网关侧无需分支。
