# starter-otel

[English](README.md) | [中文](README_CN.md)

`starter-otel` 是 Go-Spring 的统一可观测核心。它在框架层定义唯一的可观测配置
（`${spring.observability}`），构建共享的 OpenTelemetry `TracerProvider` /
`MeterProvider`，并在启动时将其安装为 OTel 进程全局。

各个已埋点的组件（gorm，后续更多）通过自身的 OTel 插件读取这些全局，因此你只需
**在这里配置一次可观测**，无需逐个适配组件。引入本 starter，整条链路即打通；不引入
时组件回落到 OTel 的 no-op 全局——零开销、无报错。

## 工作原理

```
组件（如 gorm 插件）  ──读取──▶  OTel 全局 (otel.GetTracerProvider/GetMeterProvider)
                                        ▲
starter-otel  ──启动时写入─────────────┘  otel.SetTracerProvider / SetMeterProvider
```

- **组件依赖 OTel API，而非本 starter。** 两者通过 OTel 进程全局解耦。
- **启用是全局隐式的。** 引入 `starter-otel` 即安装真实 provider；不引入则保留
  no-op 全局。
- **时机有保证。** provider 在模块 setup 阶段被提前（eager）构建，该阶段早于任何
  组件 bean 的实例化，因此组件安装插件时读到的一定是已就绪的真实 provider。

## 安装

```bash
go get go-spring.org/starter-otel
```

## 快速开始

### 1. 引入 `starter-otel` 包

```go
import _ "go-spring.org/starter-otel"
```

与一个已埋点的组件一起引入，这就是全部接线：

```go
import (
    _ "go-spring.org/starter-otel"
    _ "go-spring.org/starter-gorm-mysql"
)
```

### 2. 配置可观测

在项目的配置文件中添加可观测配置，比如通过 OTLP/gRPC 把 trace 和 metrics 同时导出
到 OTel Collector：

```properties
spring.observability.enable=true
spring.observability.service-name=my-service

spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.trace.insecure=true

spring.observability.metrics.exporter=otlp-grpc
spring.observability.metrics.endpoint=127.0.0.1:4317
spring.observability.metrics.insecure=true
```

到此为止。此后你引入的任何已埋点组件都会通过这些 provider 产出 span 和 metrics。

## 内置 Exporter

以下 exporter 均已编译进 `starter-otel`,每种信号通过 `exporter` 配置项选择其一
即可,无需额外依赖或代码。

Trace(`spring.observability.trace.exporter`):

| 取值 | 后端 | 说明 |
| --- | --- | --- |
| `otlp-grpc` | OTLP over gRPC | 默认。发往 `endpoint`(`:4317`)上的 Collector / 原生支持 OTLP 的后端。 |
| `otlp-http` | OTLP over HTTP | 同上,走 HTTP(`:4318`)。 |
| `stdout` | 标准输出 | 以 JSON 打印 span,便于本地调试。 |
| `none` | (禁用) | 不构建 `TracerProvider`。 |

Metrics(`spring.observability.metrics.exporter`):

| 取值 | 后端 | 说明 |
| --- | --- | --- |
| `otlp-grpc` | OTLP over gRPC | 默认。每隔 `interval` 推送到 `endpoint`(`:4317`)上的 Collector。 |
| `otlp-http` | OTLP over HTTP | 同上,走 HTTP(`:4318`)。 |
| `prometheus` | Prometheus(pull) | 在 `port` 上暴露独立的 `/metrics` 端点供抓取；当引入 `starter-actuator` 时，同一抓取 handler 还会挂载到管理端口（见[通过 Actuator 暴露指标](#通过-actuator-暴露指标)）。 |
| `stdout` | 标准输出 | 每隔 `interval` 以 JSON 打印 metrics。 |
| `none` | (禁用) | 不构建 `MeterProvider`。 |

若要对接上表之外的后端,保持 `otlp-grpc`/`otlp-http`,交由 OpenTelemetry
Collector 转换/路由——参见[对接多种后端](#对接多种后端)。

## 配置项参考

所有配置均位于 `${spring.observability}` 下。

| 配置项 | 默认值 | 说明 |
| --- | --- | --- |
| `enable` | `true` | 总开关；为 `false` 时本 starter 不安装任何东西。 |
| `service-name` | `${spring.application.name:=go-spring-app}` | `service.name` 资源属性;`OTEL_SERVICE_NAME` 优先。resource 同时带上 OTel 默认属性与 `OTEL_RESOURCE_ATTRIBUTES`。 |

Trace，位于 `${spring.observability.trace}`：

| 配置项 | 默认值 | 说明 |
| --- | --- | --- |
| `enable` | `true` | 启用共享的 `TracerProvider`。 |
| `exporter` | `otlp-grpc` | `otlp-grpc` \| `otlp-http` \| `stdout` \| `none`。 |
| `endpoint` | （空） | Collector 地址；为空时回落 SDK 默认（localhost:4317/:4318）。 |
| `insecure` | `true` | 对 otlp exporter 关闭 TLS。 |
| `sampler-ratio` | `1.0` | ParentBased 比例采样（`>=1` 全采，`(0,1)` 按比例；`<=0` 启动报错，关 tracing 用 `exporter=none` 或 `enable=false`）。 |
| `propagator` | `w3c` | 逗号分隔的已注册 propagator 名字列表按序复合。内建：`tracecontext`、`baggage`；`w3c`=两者（默认）。`none` 不动全局。公司用 `RegisterPropagator` 注册自己的（如具名 header propagator）再在此命名：`w3c,<name>`。 |

Metrics，位于 `${spring.observability.metrics}`：

| 配置项 | 默认值 | 说明 |
| --- | --- | --- |
| `enable` | `true` | 启用共享的 `MeterProvider`。 |
| `exporter` | `otlp-grpc` | `otlp-grpc` \| `otlp-http` \| `prometheus` \| `stdout` \| `none`。 |
| `endpoint` | （空） | Collector 地址；为空时回落 SDK 默认（localhost:4317/:4318）。 |
| `insecure` | `true` | 对 otlp exporter 关闭 TLS。 |
| `port` | `9464` | 独立 `/metrics` server 的端口（prometheus exporter）。设为 `0` 则不启动独立 server，仅通过 actuator 管理端口暴露 `/metrics`（见[通过 Actuator 暴露指标](#通过-actuator-暴露指标)）。 |
| `path` | `/metrics` | prometheus 抓取端点的路径（独立 server 与 actuator 挂载共用）。 |
| `interval` | `10s` | otlp/stdout reader 的推送间隔。 |
| `runtime.enable` | `true` | 把 Go 运行时指标（GC、heap、goroutine、GOMAXPROCS）通过 OTel contrib 喂进同一个 MeterProvider。 |
| `runtime.min-read-mem-stats-interval` | `0` | 限制 `runtime.ReadMemStats` 的调用频率；`0` 用仪表自身默认（15s）。 |

## 通过 Actuator 暴露指标

同时引入 `starter-actuator` 时，Prometheus exporter 的抓取 handler 会挂载到
actuator 管理端口（`:9370`）上——可与自身的独立 server 并存，也可完全取而代之。
运维方由此**只抓一个端口**即可同时拿到探针与指标。

这通过零依赖的 `go-spring.org/cloud/actuator/endpoint` 缝隙实现：`starter-otel` 把抓取
handler 导出为 `endpoint.Endpoint` bean，actuator 将所有此类 bean 挂载到管理
server。两个 starter 互不 import。

```go
import (
    _ "go-spring.org/starter-otel"
    _ "go-spring.org/starter-actuator"
)
```

```properties
# 仅通过 actuator 暴露 /metrics（不再另起独立指标 server）：
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0
spring.observability.metrics.path=/metrics
```

```bash
curl http://127.0.0.1:9370/metrics
```

`port` 保持非零则独立 server 与 actuator 挂载同时存在。Pod 注解与 `ServiceMonitor`
抓取示例见 actuator README 的*指标与 Kubernetes 抓取*一节。

## Trace ↔ Log 关联

`starter-otel` 在 setup 阶段默认安装 trace↔log 钩子：把 `go-spring.org/log` 的 `log.FieldsFromContext` 填上标准钩子，在每条日志记录上盖当前 span 的 `trace_id`/`span_id`（context 没有有效 span 时不贡献任何字段）。该钩子是进程级单点，应用想要不同的关联策略时在自己的 `init` 里赋值即可——starter 只在钩子仍为 nil 时安装：

```go
// 可选覆盖；starter-otel 默认已装下面的标准钩子。
func installLogCorrelation() {
	log.FieldsFromContext = func(ctx context.Context) []log.Field {
		sc := trace.SpanContextFromContext(ctx)
		if !sc.IsValid() {
			return nil
		}
		return []log.Field{
			log.String("trace_id", sc.TraceID().String()),
			log.String("span_id", sc.SpanID().String()),
		}
	}
}
```

默认钩子（或你的覆盖）就位后，一个请求的日志自动与其 trace 关联，无需任何逐调用点代码：

```go
log.Info(ctx, tag, "handling request")
// -> ...||trace_id=29b84b8a2f4eaa447120bf01282c3930||span_id=bc6627138bf150f7||msg=handling request
```

当 context 不携带有效 span 时该钩子为 no-op，因此未埋点的代码路径零开销。[示例](examples/basic/)直接使用默认钩子。

## 对接多种后端

你的应用永远只导出到**一个** OTLP 出口——通常是 OpenTelemetry Collector。向多个
后端扇出是 Collector 的职责，而非应用的职责：

```
app (starter-otel) ──OTLP──▶ Collector ──┬─▶ Jaeger / Tempo   (trace)
                                          ├─▶ Prometheus       (metrics)
                                          └─▶ Loki / ES        (log)
```

新增或替换后端只需改 Collector 配置，应用代码与配置文件一个字都不用动。若某后端原生
支持 OTLP（如 Jaeger 的 `:4317`），可将 `endpoint` 直接指向它；Prometheus 走 pull
模式，用 `exporter=prometheus` 在 `port` 上暴露抓取端点即可。

## 示例

参见 [examples/basic/](examples/basic/) 的可运行、自校验冒烟测试：引入 `starter-otel` +
`starter-actuator` 并配置一次 `${spring.observability}`，即可（1）通过 `trace_id`
将一个请求的日志关联到其 trace（`starter-otel` 默认安装 `log.FieldsFromContext` 钩子），（2）
在 actuator 管理端口上暴露 otel 的 Prometheus
`/metrics`——无需任何外部服务（tracing 用 stdout exporter，metrics 进程内抓取）。

参见 [examples/observability-stack/](examples/observability-stack/) 的真实后端栈测试
（Jaeger + Prometheus + Loki、OTel Collector 扇出、LGTM、Elasticsearch），由一个
starter-otel 应用驱动。每个 client starter 的 `examples/observability`（如
[starter-gorm-sqlite/examples/observability/](../starter-gorm-sqlite/examples/observability/)）
只做单一方案、聚焦该组件的指标、stdout trace 和访问日志验证。

## 优雅关闭

provider 以进程级 stopper（gs.RegisterStopper）注册，因此关闭时会 flush 缓冲的 span 和
metrics 并干净地关闭 exporter。

## 设计说明

* **每进程一对 provider。** `TracerProvider` 与 `MeterProvider` 是 OTel 进程全局，
  生来单例；第二个安装器（另一个做同样事的 starter）会与之打架。
* **关停时在所有组件之后 flush。** provider 注册为进程级 stopper，只在所有 server
  停止、容器关闭之后运行；最后 flush 的 ctx 无 deadline，因此最后一批数据会等待导出
  完成，而不会被关停超时掐断。
* **硬杀进程会丢缓冲数据。** `Shutdown` 是唯一 flush 点：SIGKILL / `os.Exit` /
  server 优雅退出永不返回时，trace 最多丢一个 BatchSpanProcessor 队列（默认 2048 条
  / 5 s），metric 最多丢一个 PeriodicReader 周期（默认 60 s）。pull 型 Prometheus
  exporter 无缓冲，不丢任何数据。
* **runtime metrics 是同一 MeterProvider 上的可选增值**，`MeterProvider.Shutdown`
  会一并回收——没有单独的 stop hook。
