# dubbo-go — Triple(Go-Spring 风格)

[English](README.md) | [中文](README_CN.md)

一个由 **protobuf** IDL 通过 `protoc-gen-go-triple` 生成的
[Dubbo-go](https://dubbo.apache.org/zh-cn/overview/mannual/golang-sdk/)
`GreetService` 示例,并通过可复用的 **starter-dubbo** 库以 Go-Spring 的方式装配:
provider 提供 `Driver`,`spring.dubbo.global.config-file` 指向原生
`dubbogo.yaml`(应用身份、etcd 注册中心、metrics 与 tracing 都在文件里配置),
`gs.Run()` 驱动条目对应的 `gs.Server` bean 的生命周期。`docker-compose.yml`
拉起 etcd、Prometheus、Jaeger、Loki 与 Promtail,指标和 span 落到真实后端,
而不是 stdout exporter。

采用 **Triple** 协议 —— Dubbo 在 Go 上的旗舰协议,基于 protobuf-over-HTTP/2,
与 gRPC 线格式兼容;并接入 **etcd 注册中心**做真实的**服务注册与发现**:
provider 启动时把 `greet.GreetService` 注册进 etcd;consumer 不知道 provider
的 host:port,而是从同一 etcd 解析出可用地址再发起调用。这体现的是 Dubbo
标榜的微服务治理能力,而非早期的无注册中心直连。

本示例与经典 Dubbo/Hessian2 版本 [`../classic-dubbo`](../classic-dubbo) 互为补充。dubbo-go v3
推荐使用 Triple;Hessian2 仍保留用于与 Java Dubbo 服务互通。

这是一个**可运行示例**,并非可复用的 starter 模块。

## 验证

smoke 脚本拉起 etcd 与 Prometheus/Jaeger/Loki/Promtail，启动 provider 和 consumer，断言经 etcd
发现的 Triple 往返、`/metrics` 输出 dubbo 指标、后端容器保持运行；验证口径是"端点 + 存活性"，
数据可查性仍需人工确认。

## 拓扑

```
                ┌──────────────┐
    注册        │     etcd     │    发现
  ┌────────────▶│  :2379       │◀────────────┐
  │             └──────────────┘             │
  │ greet.GreetService                       │ 解析 provider 地址
  │ → tri://<host>:20000                     │
┌─┴──────────┐                        ┌──────┴─────┐
│  provider  │◀───────── RPC ─────────│  consumer  │
│ gs.Run()   │      Greet(name)       │  一次性调用 │
│ :20000     │──────────────────────▶│  断言后退出 │
└────────────┘       echo name        └────────────┘
```

## 目录结构

```
starter/starter-dubbo/examples/observability-stack/
├── idl/greet.proto          # Protobuf IDL
├── idl/greet.pb.go          # protoc 生成的消息(请勿手改)
├── idl/greet.triple.go      # Triple 生成的桩代码(请勿手改)
├── idl/gen-code.sh          # 从 IDL 重新生成 idl/*.go
├── provider/handler.go      # GreetProvider + Driver(服务注册;registry/metrics/tracing 来自 conf/dubbogo.yaml)
├── provider/main.go         # gs.Run(),长驻并注册到 etcd
├── provider/conf/app.properties  # provider 配置(server 角色 + 注册中心 + 可观测,metrics :9090)
├── consumer/main.go         # gs 装配的消费方:starter 的 *client.Client + 一个 reference bean;断言后退出
├── consumer/conf/app.properties  # consumer 配置(关闭 HTTP server + 日志文件 + 原生配置文件)
├── consumer/conf/dubbogo.yaml    # 应用名 + etcd 注册中心 + consumer metrics/tracing
├── docker/                  # 默认后端栈的 Prometheus 与 Promtail 配置
├── docker-compose.yml       # 默认栈:etcd + Prometheus + Jaeger + Loki + Promtail
├── stacks/                  # 备选后端栈(collector 扇出、LGTM、Elastic)
└── scripts/smoke-test.sh    # 冒烟脚本 [栈名]:起后端+provider,跑 consumer,断言后自动清理
```

## 如何生成

```bash
# 工具(一次性)
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install github.com/dubbogo/protoc-gen-go-triple/v3@latest

# 从 IDL 生成消息 + Triple 桩代码(或直接执行 ./idl/gen-code.sh)
protoc --proto_path=idl \
  --go_out=paths=source_relative:./idl \
  --go-triple_out=paths=source_relative:./idl \
  idl/greet.proto
```

生成器会在 `idl/` 下产出 `greet.pb.go` 和 `greet.triple.go`;`idl/` 由
provider 与 consumer 共享。重新执行 `./idl/gen-code.sh` 只会再生成这两个文件,不会覆盖
改造后的业务代码。

> 注意:在 `runtime.Version()` 带实验后缀(如 `go1.26.1-X:jsonv2`)的 go1.26
> 工具链上,`protoc-gen-go-triple` v3.0.3 会在解析版本时 panic。需从源码重新
> 编译,并把版本串截断为纯数字部分。

## 改造:原生 Dubbo-go → Go-Spring + 注册发现

| 关注点   | Dubbo-go 脚手架                            | Go-Spring 版本                                                            |
| -------- | ------------------------------------------ | ------------------------------------------------------------------------- |
| 启动     | `main()` 中 `srv.Serve()` 阻塞             | starter 为每个实例注册一个 `gs.Server` bean,由 `gs.Run()` 驱动 Run/Stop |
| handler  | `RegisterGreetServiceHandler(svr, &impl)`  | 应用自己的 `Driver` bean,由它注册服务 |
| 是否启用 | 总是开启                                   | 每个 `spring.dubbo.server.<name>` 条目一个 `gs.Server` bean(`addr`、`protocol`) |
| 端口     | 写死的默认值                               | 取自 `conf/app.properties` 的 `${spring.dubbo.server.api.addr}` |
| 服务注册 | 无(直连)                                | `conf/dubbogo.yaml` 的 `registries:` → 注册进 etcd |
| 服务发现 | consumer `WithClientURL("host:port")` 直连 | starter 的 `*client.Client` + 一个 reference bean,按接口名从 etcd 解析地址 |
| 关停     | 进程自持                                   | 由 Go-Spring 协调优雅关停(SIGTERM → `Stop()`,注销 etcd 注册)           |

`gs.Server` 适配器位于可复用的 **starter-dubbo** 模块,这是关键:Dubbo-go 的
`Serve()` 会绑定监听端口、把 provider 注册进 etcd 后永久阻塞,因此 starter 将其
放到一个仅在 `sig.TriggerAndWait()` 之后启动的 goroutine 中运行,`Run` 则阻塞在
一个 done channel 上,由 `Stop()` 关闭它,把控制权交回 Go-Spring 的关停流程。

consumer 侧只提供 etcd 地址(在自己的 instance 上传 `dubbo.WithRegistry(...)`),
不提供 provider 地址:`greet.GreetService` 这个接口名由 Triple 生成的桩代码内置,
Dubbo 据此在 etcd 中查到一个存活的 provider 并调用。Triple 有代码生成的桩,因此
consumer 用自己的 `*client.Client` 构造桩(`greet.NewGreetService(cli)`),直接调用
`svc.Greet(ctx, req)` —— 不同于 Hessian2 兄弟目录那种反射式的 `conn.CallUnary`。
## 注册中心的选择

本示例统一用 **etcd** 便于与其他示例横向对比。Dubbo-go 原生同样支持
**Nacos**、**ZooKeeper**、**Polaris** 等:把 `provider/handler.go` 与
`consumer/main.go` 里的 `registry.WithEtcdV3()` 换成 `registry.WithNacos()` /
`registry.WithZookeeper()` / `registry.WithPolaris()` 并配上对应的
`registry.WithAddress(...)` 即可(`../discovery-*` 各有一个示例)。选用 Nacos 时还能
通过其自带的 `:8848/nacos` 控制台直接查看已注册的服务列表。

## 配置

provider 与 consumer 各自持有 `conf/app.properties`(分别在 `provider/conf/`、
`consumer/conf/`);启动时各进程 chdir 到自己的目录(见 `main.go`)加载各自的
配置文件。两者共用注册中心、应用名与 tracing 设置,只在会冲突的地方(metrics
端口、日志文件)取不同字面量,因此无需任何运行时环境变量覆盖。下方片段取自
provider 的配置。

```properties
# 关闭内置 HTTP server:provider 只暴露 Dubbo 端点,consumer 无 server 运行。
spring.http.server.enabled=false

# 地址与协议都必须显式配置,server 才会启动。
spring.dubbo.server.api.addr=127.0.0.1:20000
spring.dubbo.server.api.driver=api
spring.dubbo.global.config-file=conf/dubbogo.yaml
spring.dubbo.server.api.protocol=tri
```

其余全是各自 `conf/dubbogo.yaml` 里的 dubbo-go 原生配置块:etcd 注册中心与
metrics / tracing。consumer 把 `spring.dubbo.global.config-file` 指向自己的文件;
starter 在该 instance 上建一个 `*client.Client`,`consumer/main.go` 只负责把它变成
reference bean:

```go
gs.Provide(func(cli *client.Client) (greet.GreetService, error) {
    return greet.NewGreetService(cli,
        client.WithRequestTimeout(3*time.Second), client.WithRetries(2),
        client.WithCluster("failover"), client.WithLoadBalance("roundrobin"))
})
```

因为 client 建在该 instance 上,它自动继承文件里的 metrics 与 tracing 配置;
reference 参数则是本示例要演示的调优。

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

## 后端栈

应用只向 `127.0.0.1:4317` 说 OTLP、在 `:9090` 暴露 Prometheus、把 JSON 日志写到 `logs/`,
所以后端管道可以随意替换而代码零改动。顶层 `docker-compose.yml` 是 classic 栈;另外三套
在 `stacks/` 下,每套都是独立的 compose 工程:

| # | 栈 | 管道 | Metrics | Traces | Logs | 看点 |
|---|-------|----------|---------|--------|------|-----------|
| **1** | 默认(`docker-compose.yml`) | 应用 → 后端**直连**(无 collector) | Prometheus(抓取) | Jaeger(OTLP) | Loki(Promtail) | 最常见的起点;每种信号一个后端 |
| **2** | [`stacks/2-collector`](stacks/2-collector/) | 应用 → **OTel Collector** → 扇出 | Prometheus | Jaeger | Loki | 厂家中立的单一管道;埋点与后端解耦 |
| **3** | [`stacks/3-lgtm`](stacks/3-lgtm/) | 应用 → OTel Collector → **LGTM** | Prometheus(exemplar) | **Tempo** | Loki | **关联**:Grafana 里 trace↔日志↔指标 exemplar 互相跳转 |
| **5** | [`stacks/5-elastic`](stacks/5-elastic/) | 应用 → OTel Collector → **Elasticsearch** | Elasticsearch | Elasticsearch | Elasticsearch | 三种信号进同一个存储,在 Kibana 里看(OTel 原生,不用 Beats) |

用别的栈代替默认栈——冒烟脚本接受栈名,跑同一套断言:

```bash
docker compose -f stacks/3-lgtm/docker-compose.yml -p triple-demo-lgtm up -d   # 手动
bash scripts/smoke-test.sh 3-lgtm                                              # 一键
```

栈 5 镜像最重、预热要一分钟(冒烟脚本会等 Elasticsearch 就绪)。编号沿用当初调研时的编号:
单 ClickHouse 存储(SigNoz/Uptrace 一类)与 VictoriaMetrics 是刻意没做的。

### 各栈去哪儿看

所有 UI 都在 `127.0.0.1`;服务名统一是应用的 `triple-demo`。

- **2-collector** —— Prometheus http://127.0.0.1:9099(查
  `dubbo_provider_requests_total`);Jaeger http://127.0.0.1:16686(服务
  `triple-demo`);Grafana http://127.0.0.1:3000 → Explore → Loki →
  `{service_name="triple-demo"}`(这里的日志由 collector 而不是 Promtail 送)。
- **3-lgtm** —— Grafana http://127.0.0.1:3000 → Explore:Tempo 的 trace 链到
  Loki(按 `trace_id` 过滤)和 Prometheus;Prometheus 面板开启 *Exemplars* 后点一个点
  跳到 Tempo trace;Loki `{service_name="triple-demo"} | json` 把 `trace_id` 作为
  派生字段链到 Tempo。
- **5-elastic** —— Kibana http://127.0.0.1:5601 → *Discover* / *Observability*。
  三种信号经 collector 的 `elasticsearch` exporter 进 Elasticsearch
  (`logs-triple-demo`、`traces-triple-demo`、`metrics-triple-demo`)。

## 可观测

本示例把 dubbo-go 的 **metrics 与 tracing 打开**:provider 与 consumer 各自构建的
instance 上传原生 `dubbo.WithMetrics` / `dubbo.WithTracing` option,并在
`docker-compose.yml` 里配好一整套本地后端栈,让 metrics、traces、logs 三种信号都能
端到端看到。只有日志文件是配置。

| 信号    | 产生方                                       | 后端            | 在哪看                                             |
| ------- | -------------------------------------------- | --------------- | ------------------------------------------------- |
| Metrics | dubbo-go Prometheus exporter,端口 `:9090`    | Prometheus      | UI http://127.0.0.1:9099(查 `up`、`dubbo_*`)     |
| Traces  | dubbo-go OTel → OTLP/gRPC `127.0.0.1:4317`   | Jaeger          | UI http://127.0.0.1:16686(服务 `triple-demo`)    |
| Logs    | go-spring `log` → `logs/` 下 JSON 文件        | Loki(Promtail) | Loki HTTP API,端口 `:3100`(见下方查询)          |

### 架构与原理

provider 与 consumer 跑在**宿主机**上(由 scripts/smoke-test.sh 构建并运行);所有后端跑在
**容器**里(docker-compose.yml)。正是这条宿主机↔容器的边界,让三种信号各自走了
略微不同的路径:

```
        宿主机 (provider + consumer)             DOCKER (docker-compose.yml)
  ┌────────────────────────────────┐        ┌──────────────────────────────┐
  │ provider                       │  注册/ │ etcd            :2379         │
  │   triple (HTTP/2)   :20000     │◀─发现─▶│   服务注册中心                 │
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
collector;Jaeger 存下并在 `:16686` UI 以服务 `triple-demo` 展示。
`mode=always`/`ratio=1.0` 对每个 span 全采样,单次调用也能看到。

**(3) Logs —— 先采集再推。** 应用侧的日志**从不走网络**。go-spring 的 `log`
模块(`FileLogger` + `JSONLayout`)把结构化 JSON 行写到宿主机的
`../logs/<role>.log`。这个 `logs/` 目录被**只读 bind-mount**进 Promtail 容器的
`/var/log/app`(docker-compose.yml)。Promtail(`docker/promtail-config.yml`)
采集 `*.log`,用 positions 文件记录读取偏移,给每行打上 `job="triple-demo"` 和来源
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
dubbo_provider_requests_total{application_name="triple-demo",group="",interface="greet.GreetService",method="Greet",version="",...} 21
```

**Step 2 —— Prometheus 已抓到 provider。** 查 Prometheus 的 HTTP API(UI 在
`:9099`,其容器端口 `9090` 被重映射以避免与 provider 的 `:9090` 冲突)。

```bash
# a) 抓取目标健康(值 "1" = up)
curl -s -G 'http://127.0.0.1:9099/api/v1/query' \
  --data-urlencode 'query=up{job="triple-provider"}'

# b) dubbo 指标已进入 Prometheus
curl -s -G 'http://127.0.0.1:9099/api/v1/query' \
  --data-urlencode 'query=dubbo_provider_requests_total'
```

预期 —— `"status":"success"`,且结果的 `"value"` 以 `"21"` 结尾(`up` 查询则以
`"1"` 结尾,即健康):

```json
{"status":"success","data":{"resultType":"vector","result":[{"metric":{"__name__":"up","job":"triple-provider","instance":"host.docker.internal:9090","role":"provider","service":"triple-demo"},"value":[...,"1"]}]}}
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
curl -s 'http://127.0.0.1:16686/api/traces?service=triple-demo&limit=30'
```

预期 —— 服务列表含 `triple-demo`,traces 载荷里有多条 trace(每次 RPC 一条),
每条含一个 `operationName` 为 `Greet` 的 span:

```json
{"data":["triple-demo"],"total":1,"limit":0,"offset":0,"errors":null}
```

或打开 Jaeger UI,选服务 `triple-demo`,点 *Find Traces*:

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
  --data-urlencode 'query={job="triple-demo"}' \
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
starter-dubbo-observability-stack-etcd         Up
starter-dubbo-observability-stack-jaeger       Up
starter-dubbo-observability-stack-loki         Up
starter-dubbo-observability-stack-prometheus   Up
starter-dubbo-observability-stack-promtail     Up
```
