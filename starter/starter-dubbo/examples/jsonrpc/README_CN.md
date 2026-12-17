# dubbo-go — JSON-RPC(Go-Spring 风格)

[English](README.md) | [中文](README_CN.md)

一个使用 **JSON-RPC 2.0 协议** —— HTTP/1.1 传输 + **JSON** 负载 —— 的
[Dubbo-go](https://dubbo.apache.org/zh-cn/overview/mannual/golang-sdk/)
`GreetService` 示例,并通过可复用的 **starter-dubbo** 库以 Go-Spring 的方式装配:
`spring.dubbo.global.config-file` 指向原生 `dubbogo.yaml`(应用身份、注册中心、metrics 与
tracing 都在文件里配置),provider 提供 `Driver`,`gs.Run()` 驱动条目对应的
`gs.Server` bean 的生命周期。

与 [`../observability-stack`](../observability-stack) 中的 Triple 版本不同:JSON-RPC 协议在 dubbo-go v3
里**没有 protobuf IDL,也没有代码生成器** —— 服务就是纯 Go 结构体,注册时通过
反射读取其导出方法签名,通信线上用 `encoding/json` 序列化。JSON-RPC 是最"底线"
的互通协议:任何能发 HTTP + JSON 的调用方(curl、浏览器、没有 Dubbo SDK 的其他
语言)都可以直接调用 provider,不需要专门的客户端库。

它接入 **etcd 注册中心**做真实的**服务注册与发现**:provider 启动时把
`com.example.GreetService`(Java 风格的点分接口名)注册进 etcd;consumer 不知道
provider 的 host:port,而是从同一 etcd 解析出可用地址再发起调用。

这是一个**可运行示例**,并非可复用的 starter 模块。

## 验证

smoke 脚本拉起 etcd 与可观测后端，断言经 etcd 发现的 JSON-RPC 往返、provider `/metrics` 输出
dubbo 指标、后端容器保持运行；验证口径是"端点 + 存活性"。脚本用 `GOEXPERIMENT=nojsonv2`
规避上游 JSON 编解码问题。

## 拓扑

```
                ┌──────────────┐
    注册        │     etcd     │    发现
  ┌────────────▶│  :2379       │◀────────────┐
  │             └──────────────┘             │
  │ com.example.GreetService                 │ 解析 provider 地址
  │ → jsonrpc://<host>:20002                 │
┌─┴──────────┐                        ┌──────┴─────┐
│  provider  │◀─ JSON-RPC (HTTP/1) ───│  consumer  │
│ gs.Run()   │      Greet(name)       │  一次性调用 │
│ :20002     │──────────────────────▶│  断言后退出 │
└────────────┘       echo name        └────────────┘
```

## 目录结构

```
starter/starter-dubbo/examples/jsonrpc/
├── idl/greet.go             # 「IDL」:接口名与方法名常量
├── idl/gen-code.sh          # no-op —— JSON-RPC 无 IDL codegen
├── provider/handler.go      # GreetProvider + Driver(服务注册;registry/metrics/tracing 来自 conf/dubbogo.yaml)
├── provider/main.go         # gs.Run(),长驻并注册到 etcd
├── provider/conf/app.properties  # provider 配置(server 角色 + 注册中心 + 可观测,metrics :9090)
├── consumer/main.go         # gs 装配的消费方:starter 的 *client.Client + 一个 reference bean;断言后退出
├── consumer/conf/app.properties  # consumer 配置(关闭 HTTP server + 日志文件 + 原生配置文件)
├── consumer/conf/dubbogo.yaml    # 应用名 + etcd 注册中心 + consumer 协议/metrics/tracing
├── docker/                  # 后端栈的 Prometheus 与 Promtail 配置
├── docker-compose.yml       # 本地 etcd + Prometheus + Jaeger + Loki + Promtail
└── scripts/smoke-test.sh    # 冒烟脚本:起后端+provider,跑 consumer,断言后自动清理
```

## 如何生成

**什么都不用生成**。JSON-RPC 在 dubbo-go v3 里没有 protobuf/thrift IDL,也没有
代码生成器 —— 服务表面就是一份手写的 Go 文件(`idl/greet.go`),固定 Java 风格
接口名与方法名,再加一份匹配签名的手写 provider 结构体。
执行 `./idl/gen-code.sh` 只会打印一行 "nothing to do",只是为了与 Triple 兄弟目录保持一致
的入口。

参数和返回值可以是任意 JSON 可序列化的 Go 类型,不像 Hessian2 需要注册 POJO 表。

## 与 Triple / Dubbo 的对比

| 关注点        | Triple(`../observability-stack`)              | Dubbo/Hessian2(`../classic-dubbo`)      | JSON-RPC(本模块)                                    |
| ------------- | -------------------------------- | ------------------------------- | ---------------------------------------------------- |
| 传输          | HTTP/2                            | 原始 TCP                        | HTTP/1.1                                             |
| 负载          | protobuf                          | Hessian2                        | JSON                                                 |
| IDL           | `.proto` + `protoc-gen-go-triple` | 无 —— 手写 Go 结构体            | 无 —— 手写 Go 结构体                                 |
| 跨语言可达    | 任何 gRPC/Triple 客户端           | Java Dubbo(原生)、Hessian2 运行时 | 任何能发 HTTP + JSON 的客户端(curl、浏览器等)      |
| 客户端调用    | 类型化桩(`svc.Greet(ctx, req)`) | 反射式(`conn.CallUnary(...)`)   | 反射式(`conn.CallUnary(...)`)                       |
| 何时选它      | 纯 Go 新业务                       | 与既有 Java Dubbo 服务互通       | 调试 / 裸 HTTP 客户端 / 找不到其他共同协议的兜底方案 |

## 配置

```properties
# 关闭内置 HTTP server:provider 只暴露 JSON-RPC 端点,consumer 无 server 运行。
spring.http.server.enabled=false

# 地址与协议都必须显式配置,server 才会启动。
spring.dubbo.server.api.addr=127.0.0.1:20002
spring.dubbo.server.api.driver=api
spring.dubbo.global.config-file=conf/dubbogo.yaml
spring.dubbo.server.api.protocol=jsonrpc
```

其余全是各自 `conf/dubbogo.yaml` 里的 dubbo-go 原生配置块:etcd 注册中心与
metrics / tracing。consumer 把 `spring.dubbo.global.config-file` 指向自己的文件;
starter 在该 instance 上建一个 `*client.Client`,`consumer/main.go` 只负责把它变成
reference bean:

```go
gs.Provide(func(cli *client.Client) (*GreetService, error) {
    return NewGreetService(cli, client.WithRequestTimeout(3*time.Second), client.WithRetries(2))
})
```

文件里的 `consumer.protocol: jsonrpc` 决定 reference 走 JSON-RPC;这些参数则是
本示例要演示的 reference 调优。

## 运行

先起注册中心:

```bash
docker compose up -d      # 或 docker-compose up -d
```

终端 A —— 启动 provider(长驻,注册进 etcd):

```bash
go run ./provider
```

终端 B —— 启动 consumer(从 etcd 发现并调用):

```bash
go run ./consumer
```

consumer 预期输出:

```
Response from discovered provider: Hello, Dubbo-Go!
```

或一键冒烟(自动起后端 + provider、跑 consumer、断言、清理):

```bash
bash scripts/smoke-test.sh
```

## 可观测

本示例把 dubbo-go 的 **metrics 与 tracing 打开**:provider 与 consumer 各自构建的
instance 上传原生 `dubbo.WithMetrics` / `dubbo.WithTracing` option,并在
`docker-compose.yml` 里配好一整套本地后端栈,让 metrics、traces、logs 三种信号都能
端到端看到。只有日志文件是配置。

| 信号    | 产生方                                       | 后端            | 在哪看                                             |
| ------- | -------------------------------------------- | --------------- | ------------------------------------------------- |
| Metrics | dubbo-go Prometheus exporter,端口 `:9090`    | Prometheus      | UI http://127.0.0.1:9099(查 `up`、`dubbo_*`)     |
| Traces  | dubbo-go OTel → OTLP/gRPC `127.0.0.1:4317`   | Jaeger          | UI http://127.0.0.1:16686(服务 `jsonrpc-demo`)   |
| Logs    | go-spring `log` → `logs/` 下 JSON 文件        | Loki(Promtail) | Loki HTTP API,端口 `:3100`(见下方查询)          |

### 架构与原理

provider 与 consumer 跑在**宿主机**上(由 scripts/smoke-test.sh 构建并运行);所有后端跑在
**容器**里(docker-compose.yml)。正是这条宿主机↔容器的边界,让三种信号各自走了
略微不同的路径:

```
        宿主机 (provider + consumer)             DOCKER (docker-compose.yml)
  ┌────────────────────────────────┐        ┌──────────────────────────────┐
  │ provider                       │  注册/ │ etcd            :2379         │
  │   JSON-RPC (HTTP/1) :20002     │◀─发现─▶│   服务注册中心                 │
  │   /metrics (HTTP)   :9090      │        │                               │
  │   OTel SDK ─┐                  │        │ Prometheus      :9099 (UI)    │
  │   日志文件  │ ─┐               │        │ Jaeger    :4317 / :16686 (UI) │
  │ consumer    │  │               │        │ Loki            :3100         │
  │   /metrics  │  │    :9091      │        │ Promtail (采集 /var/log/app)  │
  │   OTel SDK ─┤  │               │        └──────────────────────────────┘
  │   日志文件  │  │               │
  └─────────────┼──┼───────────────┘
                │  │
   (1) METRICS — 拉:   Prometheus ──每 5s GET /metrics──▶ provider :9090
                       (经 host.docker.internal 访问宿主机)
   (2) TRACES  — 推:   OTel SDK ──OTLP/gRPC 上报 span──▶ Jaeger :4317 ─▶ :16686 UI
   (3) LOGS    — 采集+推: 进程 ─写▶ ../logs/*.log ◀─bind-mount─ Promtail
                       Promtail ──HTTP push──▶ Loki :3100 ─▶ 查询 API
```

**(1) Metrics —— 拉(pull)模型。** dubbo-go 的 Prometheus
registry(`dubbo.WithMetrics(metrics.WithEnabled(), metrics.WithPrometheus(), ...)`)起了一个
纯 HTTP 端点,按需渲染当前的 counter/gauge 值 —— 它自己**不主动推**。provider 在 `:9090` 提供,consumer 在
`:9091`。主动方是 Prometheus:按 `scrape_interval`(这里 5s)发 `GET /metrics`,
解析文本格式响应,给每个样本打上时间戳存下来。因为 Prometheus 在容器里而目标在
宿主机上,`docker/prometheus.yml` 把目标写成 `host.docker.internal:9090`
(Linux 经 `extra_hosts` 映射,macOS/Windows 原生支持)。指标是**懒注册**的,
`dubbo_*` 只有在首次 RPC **之后**才出现 —— 所以冒烟脚本先调用再断言。

**(2) Traces —— 推(push)模型。** dubbo-go 的 OTel 集成
(`dubbo.WithTracing(trace.WithEnabled(), ...)`)给每次 RPC 包一个 span。进程内的 batch span
processor 缓冲后,经 **OTLP/gRPC** 上报到 `dubbo.WithTracing` 传入的 endpoint(`127.0.0.1:4317`),
也就是 Jaeger 映射出来的 collector 端口。这里主动方是**应用** —— 它把 span 推给
collector;Jaeger 存下并在 `:16686` UI 以服务 `jsonrpc-demo` 展示。
`mode=always`/`ratio=1.0` 对每个 span 全采样,单次调用也能看到。

**(3) Logs —— 先采集再推。** 应用侧的日志**从不走网络**。go-spring 的 `log`
模块(`FileLogger` + `JSONLayout`)把结构化 JSON 行写到宿主机的
`../logs/<role>.log`。这个 `logs/` 目录被**只读 bind-mount**进 Promtail 容器的
`/var/log/app`(docker-compose.yml)。Promtail(`docker/promtail-config.yml`)
采集 `*.log`,用 positions 文件记录读取偏移,给每行打上 `job="jsonrpc-demo"` 和来源
`filename` 标签,再把批次**推**给 Loki 的 `:3100` HTTP API。Loki 只索引标签;
JSON 正文通过手动步骤里展示的标签选择器可查。

没有任何应用代码直接碰 Prometheus、OTel 或 Loki:metrics 与 tracing 是 dubbo-go instance option
(provider 的 `dubbogo.yaml` 配置,consumer 的 `NewConsumer` 传入),

```go
dubbo.WithMetrics(metrics.WithEnabled(), metrics.WithPrometheus(), metrics.WithPrometheusExporterEnabled(),
    metrics.WithPort(9090), metrics.WithPath("/metrics")),
dubbo.WithTracing(trace.WithEnabled(), trace.WithOtlpGrpcExporter(), trace.WithEndpoint("127.0.0.1:4317"),
    trace.WithInsecure(), trace.WithW3cPropagator(), trace.WithAlwaysMode(), trace.WithRatio(1.0)),
```

只有日志文件是配置:

```properties
# logging —— 结构化 JSON 写到 logs/provider.log,由 Promtail 采集进 Loki
logging.logger.root.type=FileLogger
logging.logger.root.layout.type=JSONLayout
logging.logger.root.dir=../logs
logging.logger.root.file=provider.log
```

**两个进程、两份配置。** provider 与 consumer 各读**自己**的
`conf/app.properties`(分别在 `provider/`、`consumer/` 下),因此会冲突的值直接
写成不同字面量即可:provider 的 metrics 在 `:9090`、日志写 `provider.log`,
consumer 的 metrics 在 `:9091`、日志写 `consumer.log`,两者都写进同一个模块根
`logs/`(经 `../logs`)供 Promtail 采集。无需任何环境变量覆盖,直接跑即可:

```bash
go run ./consumer
```

### 手动验证(逐步)

`scripts/smoke-test.sh` 只断言**端点存活**(provider 暴露 `dubbo_*` 指标、RPC 打通、无后端
容器崩溃),并**不**等待数据真正落到 Prometheus/Jaeger/Loki。下面的步骤让你逐个
信号手动复核,并写清每一步应当看到什么。请在**栈仍运行**且**至少发起过一次
RPC**之后执行。

> 所有 `curl`/`open` 目标都是 `127.0.0.1`。若你的 shell 导出了 HTTP 代理,请先把
> `127.0.0.1,localhost` 加进 `no_proxy`/`NO_PROXY`,否则本地请求会被路由到代理而
> 返回空。

**Step 0 —— 起栈并发起调用。**

```bash
docker compose up -d          # 或 docker-compose up -d
go run ./provider &           # 终端 A:长驻
go run ./consumer             # 终端 B:发起 21 次 Greet 调用(1 次规范 + 20 次批量)
```

预期:consumer 先打印规范行,再打印批量汇总,然后退出。

```
Response from discovered provider: Hello, Dubbo-Go!
Sent 21 greetings (1 canonical + 20 batch)
```

**Step 1 —— provider 暴露 `dubbo_*` 指标。** 指标是懒注册的,所以只有在 Step 0
的调用**之后**才会有数据行。

```bash
curl -s http://127.0.0.1:9090/metrics | grep '^dubbo_provider_requests_total{'
```

预期 —— `Greet` 方法的计数器,值为 `21`(Step 0 的全部调用):

```
dubbo_provider_requests_total{application_name="jsonrpc-demo",group="",interface="com.example.GreetService",method="Greet",version="",...} 21
```

**Step 2 —— Prometheus 已抓到 provider。** 查 Prometheus 的 HTTP API(UI 在
`:9099`,其容器端口 `9090` 被重映射以避免与 provider 的 `:9090` 冲突)。

```bash
# a) 抓取目标健康(值 "1" = up)
curl -s -G 'http://127.0.0.1:9099/api/v1/query' \
  --data-urlencode 'query=up{job="jsonrpc-provider"}'

# b) dubbo 指标已进入 Prometheus
curl -s -G 'http://127.0.0.1:9099/api/v1/query' \
  --data-urlencode 'query=dubbo_provider_requests_total'
```

预期 —— `"status":"success"`,且结果的 `"value"` 以 `"21"` 结尾(`up` 查询则以
`"1"` 结尾,即健康):

```json
{"status":"success","data":{"resultType":"vector","result":[{"metric":{"__name__":"up","job":"jsonrpc-provider","instance":"host.docker.internal:9090","role":"provider","service":"jsonrpc-demo"},"value":[...,"1"]}]}}
```

或打开 UI 查 `up` / `dubbo_*`:

```bash
open http://127.0.0.1:9099
```

**Step 3 —— trace 已到达 Jaeger。**

```bash
# a) 服务已注册
curl -s 'http://127.0.0.1:16686/api/services'

# b) 现在存在多条 trace,每条含一个 "Greet" span
curl -s 'http://127.0.0.1:16686/api/traces?service=jsonrpc-demo&limit=30'
```

预期 —— 服务列表含 `jsonrpc-demo`,traces 载荷里有多条 trace(每次 RPC 一条),
每条含一个 `operationName` 为 `Greet` 的 span:

```json
{"data":["jsonrpc-demo"],"total":1,"limit":0,"offset":0,"errors":null}
```

或打开 Jaeger UI,选服务 `jsonrpc-demo`,点 *Find Traces*:

```bash
open http://127.0.0.1:16686
```

**Step 4 —— 日志已到达 Loki(经 Promtail)。**

```bash
# a) Promtail 正在采集两个文件
curl -s -G 'http://127.0.0.1:3100/loki/api/v1/label/filename/values'

# b) 查询最近一小时的实际 JSON 日志行
END=$(date +%s)000000000; START=$(($(date +%s)-3600))000000000
curl -s -G 'http://127.0.0.1:3100/loki/api/v1/query_range' \
  --data-urlencode 'query={job="jsonrpc-demo"}' \
  --data-urlencode "start=$START" --data-urlencode "end=$END" \
  --data-urlencode 'limit=5'
```

预期 —— (a) 列出两个文件,(b) 返回 `"status":"success"`,含一条或多条 JSON 日志
行的 stream:

```json
{"status":"success","data":["/var/log/app/consumer.log","/var/log/app/provider.log"]}
```

**Step 5 —— 日志文件在磁盘上存在。** 两个进程都写进共享的模块根 `logs/`(各自经
`../logs`);这正是 Promtail 挂载的目录。

```bash
ls logs/
head -1 logs/provider.log
```

预期 —— 两个文件,以及结构化 JSON 行:

```
consumer.log  provider.log
{"level":"info","time":"...","fileLine":"...","tag":"_app_def","msg":"ready",...}
```

**Step 6 —— 无后端崩溃。**

```bash
docker compose ps        # 或 docker-compose ps
```

预期 —— 五个容器全部 `Up`:

```
starter-dubbo-jsonrpc-etcd         Up
starter-dubbo-jsonrpc-jaeger       Up
starter-dubbo-jsonrpc-loki         Up
starter-dubbo-jsonrpc-prometheus   Up
starter-dubbo-jsonrpc-promtail     Up
```

## 已知上游问题:Go 1.26(`jsonv2` 实验)与 dubbo-go v3.3.1 不兼容

在启用了 `jsonv2` 实验的 Go 工具链下(`runtime.Version()` 带 `-X:jsonv2`
后缀,Go 1.26 默认如此),
`dubbo.apache.org/dubbo-go/v3/protocol/jsonrpc.(*serverRequest).UnmarshalJSON`
会陷入无限递归:该方法内部对自身接收者类型调用 `encoding/json.Unmarshal`,
v2 arshaler 把该方法当成覆盖后重新分派回 `UnmarshalJSON`,goroutine 栈爆掉。
provider 进程在第一个请求上崩溃,后续 consumer 拨号同一端口就会得到
`connect: connection refused`。

示例代码本身是对的——这是 dubbo-go v3.3.1 的 JSONRPC 协议实现里的上游缺陷。
可选方案:

- 用**没有** `jsonv2` 实验的 Go 工具链(Go 构建时 `GOEXPERIMENT=nojsonv2`,
  或直接 Go 1.25)。
- 等 dubbo-go 出一版不再从自身 `UnmarshalJSON` 里调 `json.Unmarshal` 的实现。

任意工具链下 `go build ./...` / `go vet ./...` 都能通过;`scripts/smoke-test.sh` 会持续
失败,直到上游修复到位。
