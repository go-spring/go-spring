# starter-trpc 链路追踪示例

每次 tRPC 调用都由官方的 `opentelemetry` filter 自动埋点，经 OTLP 导出到 Jaeger；handler 里再开一个自己的 span，
在同一个 trace 里同时看到框架视角和应用视角。

[English](README.md) | [中文](README_CN.md)

## 学到什么

**1. 链路追踪是一个 filter 加一个插件。** 代码里匿名 import `trpc-opentelemetry/oteltrpc`，`trpc_go.yaml` 里在
`server.filter` 和 `client.filter` 各点一次名。本进程既是服务端又是客户端，所以一次调用在同一个 trace 里留下
一个 server span 和一个 client span。

**2. trace 经 OTLP 导出，`addr` 指向任何讲这个协议的后端都行。** 示例直接指向 Jaeger 自带的 collector（4317 端口），
中间不需要再放一层 OpenTelemetry Collector。

**3. 服务名取自 `trpc_go.yaml` 的 `app` 加 `server`，用点号拼接**，示例里是 `go-spring.starter-trpc-example-tracing`。
Jaeger 里按这个名字查。

**4. 应用自己的 span 用标准的 OTel API。** `otel.Tracer("greet").Start(ctx, "greet.compose")`，
tracer 来自插件安装的全局 provider，业务代码不写任何后端。

**5. 业务错误会被标记。** handler 返回 `errs.New(12001, ...)`，对应的 server span 和 client span 都带上
`error=true` 和 `trpc.status_code=12001`。这也是业务错误必须用 `errs.New` 的又一个理由。

**6. 采样率是必须关心的配置。** 插件默认的采样比例是千分之一，示例设成 `fraction: 1` 才能每次都采到。
生产环境按流量设一个比例。

**7. 这个插件的 metrics 和 logs 面向腾讯内部的平台**，需要集群地址、租户 ID、etcd 注册等。示例把它们关掉了，
指标改由 `example-observability` 里的 Prometheus 插件承担。

## 关于插件的一份补丁

`trpc-opentelemetry` 最后一个发布版停在 OpenTelemetry SDK v1.16 的 API 上，而本仓库用的是 v1.45，
直接依赖编译不过。差别只有一处：`sdk/metric.Exporter` 从"指向接口的指针"变成了接口值。

示例通过 `go.mod` 的 `replace` 使用一个带了这 6 行修复的 fork
（`github.com/lvan100/go-opentelemetry`）。补丁只动两个 metric exporter 和它们的 reader，trace 导出没有改。
这个示例的依赖就一直走这个 fork，这行 `replace` 不等上游发版。

通过内网代理第一次拉这个 fork 时，可能会连续两次返回 `504 Gateway Time-out`，第三次才成功。
这是代理去 GitHub 取模块慢，重试即可，之后会走缓存。

## 代码结构

- `idl/greet.proto`：服务定义。改完后运行 `./idl/gen.sh`
- `main.go`：服务实现（含应用自己的 span）和自断言
- `trpc_go.yaml`：filter、插件和采样配置
- `docker-compose.yml`：Jaeger，同时开查询端口和 OTLP 端口

自断言从 `jaeger.addr` 读 Jaeger，未设置时是 `http://127.0.0.1:16686`。

## 手动验证

```bash
cd starter/starter-trpc/examples/tracing
docker-compose up -d          # 先起 Jaeger
go run . -manual
```

另开一个终端发几次请求，然后打开 <http://127.0.0.1:16686> ，服务选 `go-spring.starter-trpc-example-tracing`，
就能看到由 client span、server span 和 `greet.compose` 组成的 trace。也可以直接查 API：

```bash
curl 'http://127.0.0.1:16686/api/traces?service=go-spring.starter-trpc-example-tracing&limit=5'
```

验证完成后 `Ctrl+C` 退出服务，`docker-compose down -v` 关掉 Jaeger。

## 冒烟测试

```bash
./check.sh
```

脚本起一个 Jaeger，示例自己发两次调用（一次成功、一次失败），再从 Jaeger 把 trace 查回来，
断言同一个 trace 里有 client span、server span、handler 的 span，且失败的那次被标记为错误。
需要 docker，没有 docker 时自动跳过，退出码 0 表示通过。
