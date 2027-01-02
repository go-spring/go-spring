# dubbo-go — REST(Go-Spring 风格)

[English](README.md) | [中文](README_CN.md)

一个使用 **REST 协议** —— HTTP/1.1 传输 + go-restful 逐方法(动词、路径、参数来源)路由
—— 的 [Dubbo-go](https://dubbo.apache.org/zh-cn/overview/mannual/golang-sdk/)
`GreetService` 示例,并通过可复用的 **starter-dubbo** 库以 Go-Spring 的方式装配:
`spring.dubbo.global.config-file` 指向原生 `dubbogo.yaml`(应用身份、注册中心、metrics 与
tracing 都在文件里配置),provider 提供 `Server` bean,`smoke.Run()` 驱动条目对应的
`gs.Server` bean 的生命周期。

与 [`../observability-stack`](../observability-stack) 的 Triple 版本不同:REST 没有 protobuf IDL,也没有
代码生成器;与 [`../classic-dubbo`](../classic-dubbo)/[`../jsonrpc`](../jsonrpc) 的兄弟示例也不同:
**REST 不能仅靠方法反射**驱动 —— dubbo-go 需要一份 `RestServiceConfig` 映射把每个
Go 方法钉到具体的 `(HTTP 动词、URL 路径、参数来源)` 三元组上,才能在 Serve 前完成
路由注册。provider 端在 `provider/handler.go` 里安装该映射,consumer 端在
`consumer/main.go` 里安装同名映射,两侧必须一致,且都必须在进程注册/拨号前就位。

它接入 **etcd 注册中心**做真实的**服务注册与发现**:provider 启动时把
`com.example.GreetService`(Java 风格的点分接口名)注册进 etcd;consumer 不知道
provider 的 host:port,而是从同一 etcd 解析出可用地址再发起调用。

这是一个**可运行示例**,并非可复用的 starter 模块。

## 验证

provider 与 consumer 用同一份 `RestServiceConfig` 固定 verb/path 映射，consumer 经 etcd 发现后
只调用一次；smoke 脚本只拉起 etcd，断言 REST 往返成功、`/metrics` 输出 dubbo 指标、
日志文件写入 `logs/`、trace span 输出到 provider 的 stdout。

## 拓扑

```
                ┌──────────────┐
    注册        │     etcd     │    发现
  ┌────────────▶│  :2379       │◀────────────┐
  │             └──────────────┘             │
  │ com.example.GreetService                 │ 解析 provider 地址
  │ → rest://<host>:20003                    │
┌─┴──────────┐                        ┌──────┴─────┐
│  provider  │◀──── REST (HTTP/1) ────│  consumer  │
│ smoke.Run │  GET /greet?name=...   │  一次性调用 │
│ :20003     │──────────────────────▶│  断言后退出 │
└────────────┘   echo name (JSON)     └────────────┘
```

## 目录结构

```
starter/starter-dubbo/examples/rest/
├── idl/greet.go             # 「IDL」:接口名、方法名、HTTP 动词/路径/查询键常量
├── idl/gen.sh               # no-op —— REST 无 IDL codegen
├── provider/handler.go      # GreetProvider(Go 结构体)+ RestServiceConfig
├── provider/main.go         # Server bean(服务注册)+ smoke.Run(),长驻并注册到 etcd
├── consumer/main.go         # 注册 RestServiceConfig + gs 装配的消费方:starter 的 client + 一个 reference bean
├── provider/conf/app.properties  # provider 配置(server 条目、日志文件、原生文件指针)
├── provider/conf/dubbogo.yaml    # 应用名 + etcd 注册中心 + metrics/tracing
├── consumer/conf/app.properties  # consumer 配置(原生文件指针)
├── consumer/conf/dubbogo.yaml    # 应用名 + etcd 注册中心 + consumer 协议/metrics/tracing
├── docker-compose.yml       # 本地 etcd
└── scripts/smoke-test.sh    # 冒烟脚本:起 etcd+provider,跑 consumer,断言后自动清理
```

## 如何生成

**什么都不用生成**。REST 在 dubbo-go v3 里没有 protobuf/thrift IDL,也没有代码
生成器 —— 服务表面就是手写的 Go 文件(`idl/greet.go`)——固定 Java 风格接口名、
方法名、HTTP 动词/路径/查询键常量——再加一份匹配签名的手写 provider 结构体,以及
provider/consumer 各自手写的 `RestServiceConfig` 映射。执行 `./idl/gen.sh` 只会打印
一行 "nothing to do",只是为了与 Triple 兄弟目录保持一致的入口。

## 与其他协议的对比

| 关注点        | Triple(`../observability-stack`)              | Dubbo/Hessian2(`../classic-dubbo`)      | JSON-RPC(`../jsonrpc`)             | REST(本模块)                                       |
| ------------- | -------------------------------- | ------------------------------- | ----------------------------------- | ---------------------------------------------------- |
| 传输          | HTTP/2                            | 原始 TCP                        | HTTP/1.1                            | HTTP/1.1                                             |
| 负载          | protobuf                          | Hessian2                        | JSON-RPC 2.0 信封                    | 纯 JSON,无信封                                       |
| URL 布局      | 协议固定                          | 协议固定                        | 协议固定(`POST /<interface>`)      | 每个方法自定义(动词 + 路径 + 参数来源)             |
| IDL           | `.proto` + `protoc-gen-go-triple` | 无 —— 手写 Go 结构体            | 无 —— 手写 Go 结构体                 | 无 —— Go 结构体 + 手写 RestServiceConfig 映射         |
| 客户端连接    | 类型化桩                          | 只需接口名                      | 只需接口名                          | 接口名 + 方法映射                                     |
| 跨语言可达    | 任何 gRPC/Triple 客户端           | Java Dubbo(原生)、Hessian2 运行时 | 任何能发 HTTP + JSON 的客户端       | 任何能发 HTTP 的客户端(curl、浏览器、网关等)         |
| 何时选它      | 纯 Go 新业务                       | 与既有 Java Dubbo 服务互通       | 调试 / 裸 HTTP / 兜底                | 对外 REST API、网关友好的端点                        |

## 配置

```properties

# 配置了地址 dubbo server 才会启动。
spring.dubbo.server.api.addr=127.0.0.1:20003
spring.dubbo.global.config-file=conf/dubbogo.yaml
spring.dubbo.server.api.protocol=rest
```

其余全是各自 `conf/dubbogo.yaml` 里的 dubbo-go 原生配置块:etcd 注册中心、
metrics / tracing,以及 `consumer.protocol: rest`。consumer 把
`spring.dubbo.global.config-file` 指向自己的文件;starter 在该 instance 上建一个
`*client.Client`,`consumer/main.go` 只负责把它变成 reference bean:

```go
gs.Provide(func(cli *client.Client) (*GreetService, error) {
    return NewGreetService(cli, client.WithRequestTimeout(3*time.Second))
})
```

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

或一键冒烟(自动起 etcd + provider、跑 consumer、清理):

```bash
bash scripts/smoke-test.sh
```

## 可观测

本示例只通过 dubbo-go 原生的 `conf/dubbogo.yaml` 打开 **metrics 与 tracing**,不依赖任何外部
可观测后端:`docker-compose.yml` 里只有 etcd。provider 与 consumer 各自在自己的 `dubbogo.yaml`
里配置 `metrics:` 与 `otel:` 块;日志文件则是 provider `conf/app.properties` 里的 go-spring
`log` 配置(consumer 没有文件日志,输出到控制台)。

| 信号    | 产生方                                                  | 在哪看                                                     |
| ------- | ------------------------------------------------------- | ---------------------------------------------------------- |
| Metrics | dubbo-go Prometheus exporter,provider `:9090`、consumer `:9091` | `curl http://127.0.0.1:9090/metrics`(查 `dubbo_*`)       |
| Traces  | dubbo-go OTel,export 到 stdout                          | provider 的 stdout(`"Name": "Greet"` span)                 |
| Logs    | go-spring `log` → `logs/provider.log`                   | 本地 `logs/` 目录下的结构化 JSON 行                      |

### 配置与原理

provider 与 consumer 的 `conf/dubbogo.yaml` 里对应配置如下(consumer 的 `port` 是 `9091`,
`consumer:` 块里声明 `protocol: rest`):

```yaml
dubbo:
  application:
    name: rest-demo
  registries:
    etcdv3:
      protocol: etcdv3
      address: 127.0.0.1:2379
  metrics:
    enable: true
    protocol: prometheus
    port: "9090"
    path: /metrics
    prometheus:
      exporter:
        enabled: true
  otel:
    tracing:
      enable: true
      exporter: stdout
      propagator: w3c
      sample-mode: always
```

**(1) Metrics —— 应用自己暴露的 HTTP 端点。** `metrics:` 打开 dubbo-go 内置的 Prometheus
exporter,provider 在 `:9090`、consumer 在 `:9091` 提供 `/metrics`,按需渲染当前的
counter/gauge 值,不需要外部 Prometheus 抓取。指标是**懒注册**的,`dubbo_*` 只有在首次 RPC
**之后**才出现 —— 所以冒烟脚本先调用再断言。没有应用代码直接碰 metrics:`metrics:` 由 dubbo-go
按配置自动给 provider 与 consumer 追加 filter。

**(2) Traces —— 写到 stdout。** `otel.tracing.exporter: stdout` 把每次 RPC 的 span 以 JSON 写到
进程 stdout;`sample-mode: always` 全采样,`propagator: w3c` 传递上下文。进程内的 batch span
processor 缓冲后定期 flush,因此 provider 在调用后约 5 秒会把 `"Name": "Greet"` 的 server span
写到终端 A 的 stdout。冒烟脚本在 consumer 结束后 `sleep 6`,再在 provider 的 stdout 里 grep
span。

**(3) Logs —— 本地 JSON 文件。** go-spring 的 `log` 模块(`FileLogger` + `JSONLayout`)把结构化
JSON 行写到 `../logs/provider.log`:

```properties
# logging —— 结构化 JSON 写到 logs/provider.log
logging.logger.root.type=FileLogger
logging.logger.root.layout.type=JSONLayout
logging.logger.root.dir=../logs
logging.logger.root.file=provider.log
```

**两个进程、两份配置。** provider 与 consumer 各读**自己**的 `conf/app.properties`(分别在
`provider/`、`consumer/` 下;`smoke.Run` 会 chdir 到调用方所在目录,因此 `../logs` 解析为模块根
下的 `logs/`)。provider 的 metrics 在 `:9090`、日志写 `provider.log`;consumer 的 metrics 在
`:9091`、trace 同样走 stdout,但没有配置文件日志,只输出到控制台。无需任何环境变量覆盖。

### 手动验证(逐步)

`scripts/smoke-test.sh` 覆盖了完整链路:等 etcd 健康、启动 provider、断言 `/metrics` 有
`dubbo_*`、运行 consumer 断言回显、`sleep 6` 后断言 `logs/` 里有日志文件且 provider stdout
里有 `Greet` span。下面的步骤让你手动复核每种信号。请在**至少发起过一次 RPC**之后执行;
curl 目标是 `127.0.0.1`,若 shell 导出了 HTTP 代理,先把 `127.0.0.1,localhost` 加进
`no_proxy`/`NO_PROXY`。

**Step 0 —— 起 etcd 并发起调用。** 终端 A 保持前台输出,span 会写到它的 stdout。

```bash
docker compose up -d          # 或 docker-compose up -d
go run ./provider             # 终端 A:长驻,stdout 有 provider span
```

终端 B:

```bash
go run ./consumer             # 发起一次 Greet 调用后退出
```

预期:

```
Response from discovered provider: Hello, Dubbo-Go!
```

**Step 1 —— provider 暴露 `dubbo_*` 指标。** 指标是懒注册的,所以只有在 Step 0
的调用**之后**才会有数据行。

```bash
curl -s http://127.0.0.1:9090/metrics | grep '^dubbo_provider_requests_total{'
```

预期 —— `Greet` 方法的计数器,值为 `1`(Step 0 的唯一一次调用):

```
dubbo_provider_requests_total{application_name="rest-demo",group="",interface="com.example.GreetService",method="Greet",version="",...} 1
```

**Step 2 —— span 已输出到 stdout。** 等 batch exporter flush(约 5 秒),在终端 A 的输出里找
provider 侧 span,含 `"Name": "Greet"`、`rpc.system=apache_dubbo`、
`rpc.service=com.example.GreetService`。若用脚本方式运行,可查看 `scripts/smoke-test.sh`
捕获的 provider stdout。

**Step 3 —— 日志文件在磁盘上存在。**

```bash
ls logs/
head -1 logs/provider.log
```

预期 —— 只有 `provider.log` 一个文件(consumer 未配置文件日志,输出到控制台),
以及结构化 JSON 行:

```
provider.log
{"level":"info","time":"...","fileLine":"...","tag":"_app_def","msg":"ready",...}
```

**Step 4 —— 后端容器无异常。**

```bash
docker compose ps        # 或 docker-compose ps
```

预期 —— 只有 etcd 一个容器 `Up`:

```
starter-dubbo-rest-etcd         Up
```

需要接真实 trace 后端(Jaeger、OTLP collector 等)时,把 `otel.tracing.exporter` 改成对应
exporter 并在 `conf/dubbogo.yaml` 里配置 endpoint 即可;本示例刻意只保留核心配置,真实后端栈见
[starter-otel/examples/observability-stack](../../../starter-otel/examples/observability-stack/)。
