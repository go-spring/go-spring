# starter-trpc 可观测性示例

一次 tRPC 调用，用三种方式观测，全部靠 `trpc_go.yaml` 和匿名 import 的官方插件完成：
Prometheus 格式的调用量指标、业务自己的计数器、admin 里的 rpcz 调用记录；外加一个把每个请求打成日志的 filter。

[English](README.md) | [中文](README_CN.md)

## 学到什么

**1. 可观测在 trpc 里是插件 + filter。** 每种观测能力都是一个插件包，代码里匿名 import，yaml 里点名：

| 能力 | import | yaml 里怎么开 |
| --- | --- | --- |
| 调用指标 | `trpc-metrics-prometheus` | `plugins.metrics.prometheus` + filter `prometheus` |
| 业务指标 | trpc-go 自带的 `metrics` 包 | 代码里 `metrics.IncrCounter`，落到同一个 sink |
| 调用记录 | 内置 | `server.admin.rpcz`，通过 admin 的 `/cmds/rpcz/spans` 读 |
| 请求日志 | `trpc-filter/debuglog` | `plugins.tracing.debuglog` + filter `debuglog` |
| 日志输出 | 内置 | `plugins.log.default`：writer、滚动文件、JSON 格式 |
| 运行时指标 | `trpc-metrics-runtime` | 匿名 import + `plugins.runtime.stat` |

**2. Prometheus 插件自己起一个 HTTP 端口。** 它不挂在 admin 上，而是监听配置里的 `ip:port`，路径 `/metrics`。
指标名是 `<namespace>_<subsystem>_<指标>`，例如 `Development_trpc_ServerFilter_requests`。

**3. `prometheus` filter 自动给每次调用打点。** server 侧和 client 侧各一份，按服务、方法、返回码分维度：

```
Development_trpc_ServerFilter_requests{CallerMethod="",CalleeMethod="/trpc.helloworld.observe.Greeter/SayHi",Code="0",...}
```

所以业务错误码（示例里的 12001）会自然成为一个维度值，错误率可以直接算出来。

**4. 业务指标用 `metrics.IncrCounter` 等标准接口上报。** 官方要求服务只用这套接口，框架才能把指标对接到监控平台；
业务代码不关心后端是什么，换成别的 metrics 插件不用改代码。

**5. rpcz 是进程内的调用记录。** `server.admin.rpcz` 配上 `fraction: 1` 就记录每一次调用，存在内存里，
通过 admin 的 `/cmds/rpcz/spans?num=N` 查看。它不是链路追踪，排查单机问题时不用外部后端。

**6. 日志本身也是插件。** `plugins.log.default` 是一组输出：这里是一个滚动文件，JSON 格式、
同步写入。debuglog filter 的请求日志会落到 `logs/observability.log`，自测会把它读回来断言。

**7. 运行时指标只需一个 import。** `trpc.group/trpc-go/trpc-metrics-runtime` 每分钟把
goroutine 数、线程数、GOMAXPROCS、GC 停顿和内存写入同一个指标 sink；`plugins.runtime.stat`
是开关。它的周期太长，冒烟测试里只接线、不断言。

**8. debuglog 有四种形态。** `debuglog`（完整）、`simpledebuglog`（不打请求体）、`pjsondebuglog`、`jsondebuglog`，
filter 里写哪个就用哪个；也可以在插件配置里细调。

## 关于链路追踪

trpc 官方的 OpenTelemetry 插件（`trpc-opentelemetry`）最后一个版本停在 OpenTelemetry SDK v1.16 的 API 上，
和本仓库的 v1.45 差一处接口（`metric.Exporter`），直接依赖编译不过。差别只有 6 行，`example-tracing` 通过一个
带了修复的 fork 用上了它，链路追踪的示例在那里。这个示例只管指标、调用记录和日志。

## 代码结构

- `idl/greet.proto`：服务定义
- `main.go`：服务实现（含一个业务计数器）和自断言
- `trpc_go.yaml`：filter、插件、admin 的 rpcz 配置

## 手动验证

```bash
cd starter/starter-trpc/examples/observability
go run . -manual
```

另开一个终端：

```bash
curl 127.0.0.1:8113/metrics | grep -i greet            # 指标
curl '127.0.0.1:11015/cmds/rpcz/spans?num=5'            # 最近的调用
curl 127.0.0.1:11015/cmds/loglevel?logger=default -XPUT -d value="debug"   # 看更多日志
```

验证完成后 `Ctrl+C` 退出服务。

## 冒烟测试

```bash
./check.sh
```

自断言指标里有两种返回码和业务计数器、rpcz 里有这次的调用。不需要任何外部服务，退出码 0 表示通过。
