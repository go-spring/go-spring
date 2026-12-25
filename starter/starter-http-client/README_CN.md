# starter-http-client

[English](README.md) | [中文](README_CN.md)

`starter-http-client` 是 Go-Spring **声明式 HTTP 客户端**的运行时部分——对标
Spring 的 OpenFeign / `@HttpExchange`。你在 IDL 中把远程服务声明为一个接口,用
[`gs-http-gen`](../../gs/gs-http-gen) 生成调用代码,再设好 `Target` 即可调用。服务发现、负载均衡、韧性(限流/熔断/重试)
以及链路追踪透传都已替你接好,一次微服务调用不再需要为每个客户端手工拼装拨号器
和熔断器。

Go 没有运行时代理,所以与 Feign 不同,调用代码由代码生成在构建期产出,而非依赖
反射——同样的声明式体验,但没有运行时魔法。生成的代码只依赖 stdlib
(`net/http` + `httpclt`),本 starter 负责提供它运行所需的传输层。

## 安装

```bash
go get go-spring.org/starter-http-client
```

## 工作原理

```
 生成的 Client (gs-http-gen)          starter-http-client
 ┌───────────────────────────┐       ┌──────────────────────────────────────┐
 │ Greet(ctx, req)           │       │ *http.Client.Transport =              │
 │   HTTPClient ─────────────┼──────▶│   resilience → discovery+LB → trace  │
 └───────────────────────────┘       └──────────────────────────────────────┘
```

生成的 `Client` 只持有一个 `Target`。本 starter 为每个配置项装配一个
`http.RoundTripper`,并通过替换 `httpclt.DoRequest`(`stdlib/httpclt` 唯一的发送缝)
安装一个按调用方 `Target` 分派的 hook,生成客户端与手写调用方都零接线接入。每条
`http.RoundTripper` 由 [`starter-http-client/httpx`](httpx)
用三个可组合的 stdlib 抽象装配而成,全部收敛在同一个 `http.RoundTripper` 缝隙上:

* [`discovery`](../../cloud/discovery) —— 设置了 `service-name` 时,`Resolver`
  持续维护最新的端点快照;
* [`loadbalance`](../../cloud/governance/dataplane/outbound/loadbalance) —— `Pool` 为每次请求挑选一个存活端点
  (任意已注册策略,并可选离群剔除),传输层随即把请求主机改写为该端点;
* [`resilience`](../../cloud/governance/dataplane/outbound/resilience) —— 可选的执行器包裹整条链路,使限流、
  熔断与重试保护每一次调用。由于它位于负载均衡器**之外**,重试会重新挑选一个
  新端点,而熔断器则以逻辑服务名为键。

## 快速开始

### 1. 声明接口并生成客户端

在 IDL 中描述远程调用(见 [examples/load/wiring_test.go/idl/greet.idl](examples/load/wiring_test.go/idl/greet.idl)),用
`gs-http-gen --client` 生成 Go 客户端。生成的包([examples/load/wiring_test.go/proto](examples/load/wiring_test.go/proto))
提供一个只含 `Target` 字段的 `Client` 结构体。

### 2. 引入 starter 并配置客户端实例

```go
import _ "go-spring.org/starter-http-client"
```

`spring.http-client` 前缀即实现名,因此其下每个条目都是实例,为进程级 transport 贡献一条
路由;没有 `backend` 判别字段,也没有 family 级 `default` 桶。在直连地址与经由发现的服务之间
切换,只需改配置——调用代码始终不变。见
[examples/load/wiring_test.go/conf/app.properties](examples/load/wiring_test.go/conf/app.properties):

```properties
# 直连地址 —— 固定到某台主机,不走发现。
spring.http-client.direct.addr=127.0.0.1:9471

# 服务发现 + 负载均衡 —— 按逻辑名路由。LB 策略与端点剔除同样是治理规则(见下文),不是这里的 key。
spring.http-client.discovered.service-name=greet-svc
spring.http-client.discovered.discovery=static

# 韧性与端点选择不在这里配置:策略写在治理规则文档的 spring.governance.* 下(各策略根;
# conf/governance.properties,由示例的 source starter（source.go）接线)。连续 2 次失败熔断:
#   spring.governance.client.resilience.error-threshold=2
#   spring.governance.client.resilience.open-duration=30s
spring.http-client.guarded.addr=127.0.0.1:9473
```

### 3. 调用

生成的客户端直接给 `Target` 即可——无需注入任何东西,已安装的 transport 按 target
分派。见 [examples/load/wiring_test.go/main.go](examples/load/wiring_test.go/main.go):

```go
client := &proto.Client{Target: "greet-svc"}
_, resp, err := client.Greet(ctx, &proto.GreetReq{Name: "Grace"})
```

## 核心特性

[main.go](examples/load/wiring_test.go/main.go) 会启动三个进程内后端,并端到端断言全部四项结果:

* **直连地址** —— `direct` 客户端固定到某个后端。
* **服务发现 + 负载均衡** —— `discovered` 客户端按服务名路由,在多个实例间轮询
  (通过 `servedBy` 字段在两者间跳变来观测)。
* **韧性** —— `guarded` 客户端指向一个总是失败的后端;超过错误阈值后熔断器打开,
  后续调用以 `resilience.ErrCircuitOpen` 快速失败,不再触网。
* **链路追踪透传** —— 客户端 span 注入 W3C `traceparent` 头,后端原样回显,因此
  同一个 `trace_id` 在两端都可观测。

## 配置项

| 配置键 | 默认值 | 说明 |
| --- | --- | --- |
| `spring.http-client.<name>.addr` | — | 直连 `host:port`,`service-name` 为空时才拨号。同时配了 `service-name` 的条目经发现路由、忽略 `addr`(starter 会告警);mesh 模式下反过来。 |
| `spring.http-client.<name>.service-name` | — | 经由发现解析的逻辑名——一个寻址选择:只要设置(非 mesh 模式)就由它路由,同时是治理 service label。 |
| `spring.http-client.<name>.discovery` | — | 已注册的发现后端名,`service-name` 路由时(即非 mesh 模式)必填。没有家族级回退。 |
| `spring.http-client.<name>.driver` | — | 按名指定装配该实例的 Driver bean。留空表示容器中唯一的 `Driver` bean——仅当只有内置 `DefaultDriver`（始终注册）时成立；应用自己注册了 `Driver` 后留空即歧义报错，须写明用哪个 bean。嵌 `DefaultDriver` 在装配产物外加 auth/metric，或整体替换为自己的 `httpx.NewTransport` 调用。 |
| `spring.http-client.<name>.oauth2` | — | 按名引用一个 `oauth2.TokenSource` bean(即 `spring.security.oauth2.client.registration.<id>` 的注册 id,`starter-oauth2-client` 以该名导出),该实例的每次调用都带上它的 Bearer token;token 层在最外层,下面 transport 的每次重试都是完整且已认证的请求。留空 = 不带凭据。 |
| `spring.http-client.<name>.tls.enabled` | `false` | 打开该 entry 的 TLS 配置面(完整 `tls.*`:cert-file/key-file/ca-file/server-name/insecure-skip-verify)。 |

韧性、故障注入与端点选择在这里**没有配置 key**:它们是按服务的策略,写在治理规则文档里(见
cloud/governance/controlplane/source 的 USAGE_CN.md)。治理服务标签只要设置了 `service-name` 就是 `http:<service-name>`——
标签跟随路由身份——只配 `addr` 的条目才是 `http:<addr>`。单次请求超时来自 `spring.governance.client.resilience.timeout`;负载均衡策略与端点剔除来自
命中该标签的规则上的 `balancer` / `request-failures` / `suspend-for`。

本 starter 在装配期即快速失败:`addr` 与 `service-name` 至少设置其一(`config.go`);
`service-name` 路由时 `discovery` 必填——由 `starter-http-client/httpx` 施加,mesh 模式也在那里判定。

## 可观测性

可观测能力内置在 [`starter-http-client/httpx`](httpx):底层传输自动包
[`otelhttp`](https://pkg.go.dev/go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp),
启用韧性的执行器还会包 fault + observe(outcome 分维指标 + 按
每次出站请求都会产生一个客户端 span,并通过
[`starter-otel`](../starter-otel) 安装的 OpenTelemetry 全局对象注入 W3C
`traceparent` 头。没有 `starter-otel` 时这些全局对象是空实现——不产生 span,也不
改动请求字节。这与其他客户端类 starter 采用的零配置开箱一致。

## 切换韧性后端

`resilience.driver=default` 使用内置的零依赖实现。切换到 Sentinel 只需
`driver=sentinel` 外加空导入 [`starter-governance-sentinel`](../starter-governance-sentinel),
无需改动任何代码。

## 设计说明

* **重试要求可重放的请求体。** 重试循环会重放请求，因此只支持一次读取的 body
  （没有 `GetBody`）无法重试。
* **没有默认单例。** 与一次性的 `http.Client` 不同，本 starter 构建的每个客户端都是
  `spring.http-client.<name>` 下的具名实例；再加一个只是配置变更。
* **`Target` 是分派键，不是路由。** 调用方的 `Target` 指名的是条目——设了 `service-name`
  就是它,否则是 `addr`(路由身份)——分派 transport 按它查出装配好的 transport;请求
  物理上发到哪里(某个发现端点或固定 addr)由 `httpx` 决定,`Target` 除了选中条目
  之外**不影响寻址**。
* **刷新会回收资源。** transport 是 `io.Closer`；starter 的 destroy 会释放其后的
  服务发现 watch 与 resilience executor，故刷新时移除的实例不会留下 goroutine。

