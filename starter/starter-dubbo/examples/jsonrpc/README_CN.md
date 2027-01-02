# dubbo-go — JSON-RPC(Go-Spring 风格)

[English](README.md) | [中文](README_CN.md)

一个使用 **JSON-RPC 2.0 协议** —— HTTP/1.1 传输 + **JSON** 负载 —— 的
[Dubbo-go](https://dubbo.apache.org/zh-cn/overview/mannual/golang-sdk/)
`GreetService` 示例,并通过可复用的 **starter-dubbo** 库以 Go-Spring 的方式装配:
`spring.dubbo.global.config-file` 指向原生 `dubbogo.yaml`(应用身份、注册中心、metrics 与
tracing 都在文件里配置),provider 提供 `Server` bean,`smoke.Run()` 驱动条目对应的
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

smoke 脚本只拉起 etcd，断言经 etcd 发现的 JSON-RPC 往返、provider `/metrics` 输出 dubbo
指标且请求计数随批量调用增长、日志文件写入 `logs/`、trace span 输出到 provider 的 stdout。
脚本用 `GOEXPERIMENT=nojsonv2` 规避上游 JSON 编解码问题。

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
│ smoke.Run │      Greet(name)       │  一次性调用 │
│ :20002     │──────────────────────▶│  断言后退出 │
└────────────┘       echo name        └────────────┘
```

## 目录结构

```
starter/starter-dubbo/examples/jsonrpc/
├── idl/greet.go             # 「IDL」:接口名与方法名常量
├── idl/gen.sh               # no-op —— JSON-RPC 无 IDL codegen
├── provider/handler.go      # GreetProvider
├── provider/main.go         # Server bean(服务注册)+ smoke.Run(),长驻并注册到 etcd
├── provider/conf/app.properties  # provider 配置(server 条目、日志文件、原生文件指针)
├── consumer/main.go         # gs 装配的消费方:starter 的 *client.Client + 一个 reference bean;断言后退出
├── consumer/conf/app.properties  # consumer 配置(日志文件 + 原生文件指针)
├── consumer/conf/dubbogo.yaml    # 应用名 + etcd 注册中心 + consumer 协议/metrics/tracing
├── docker-compose.yml       # 本地 etcd
└── scripts/smoke-test.sh    # 冒烟脚本:起 etcd+provider,跑 consumer,断言后自动清理
```

## 如何生成

**什么都不用生成**。JSON-RPC 在 dubbo-go v3 里没有 protobuf/thrift IDL,也没有
代码生成器 —— 服务表面就是一份手写的 Go 文件(`idl/greet.go`),固定 Java 风格
接口名与方法名,再加一份匹配签名的手写 provider 结构体。
执行 `./idl/gen.sh` 只会打印一行 "nothing to do",只是为了与 Triple 兄弟目录保持一致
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

# 地址与协议都必须显式配置,server 才会启动。
spring.dubbo.server.api.addr=127.0.0.1:20002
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

或一键冒烟(自动起 etcd + provider、跑 consumer、断言、清理):

```bash
bash scripts/smoke-test.sh
```

## 可观测

本示例只通过 dubbo-go 原生的 `conf/dubbogo.yaml` 打开 **metrics 与 tracing**,不依赖任何外部
可观测后端:`docker-compose.yml` 里只有 etcd。provider 与 consumer 各自在自己的 `dubbogo.yaml`
里配置 `metrics:` 与 `otel:` 块;日志文件则是 `conf/app.properties` 里的 go-spring `log` 配置。

| 信号    | 产生方                                                  | 在哪看                                                     |
| ------- | ------------------------------------------------------- | ---------------------------------------------------------- |
| Metrics | dubbo-go Prometheus exporter,provider `:9090`、consumer `:9091` | `curl http://127.0.0.1:9090/metrics`(查 `dubbo_*`)       |
| Traces  | dubbo-go OTel,export 到 stdout                          | provider / consumer 的 stdout(`"Name": "Greet"` span)      |
| Logs    | go-spring `log` → `logs/provider.log`、`logs/consumer.log` | 本地 `logs/` 目录下的结构化 JSON 行                      |

### 配置与原理

provider 与 consumer 的 `conf/dubbogo.yaml` 里对应配置如下(consumer 的 `port` 是 `9091`,
`consumer:` 块里声明 `protocol: jsonrpc`):

```yaml
dubbo:
  application:
    name: jsonrpc-demo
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
processor 缓冲后定期 flush,因此在发起调用后等约 5 秒,终端 A(provider)的输出里能看到 `"Name": "Greet"` 的 server span。
冒烟脚本在 consumer 结束后 `sleep 6`,再在 provider 的 stdout 里 grep span。

**(3) Logs —— 本地 JSON 文件。** go-spring 的 `log` 模块(`FileLogger` + `JSONLayout`)把结构化
JSON 行写到 `../logs/<role>.log`:

```properties
# logging —— 结构化 JSON 写到 logs/provider.log
logging.logger.root.type=FileLogger
logging.logger.root.layout.type=JSONLayout
logging.logger.root.dir=../logs
logging.logger.root.file=provider.log
```

**两个进程、两份配置。** provider 与 consumer 各读**自己**的 `conf/app.properties`(分别在
`provider/`、`consumer/` 下;`smoke.Run` 会 chdir 到调用方所在目录,因此 `../logs` 解析为模块根
下的 `logs/`)。两者都写进同一个模块根 `logs/`:provider 的 metrics 在 `:9090`、日志写
`provider.log`;consumer 的 metrics 在 `:9091`、日志写 `consumer.log`,批量调用时
`consumer/main.go` 还会为每次调用记一条 `greet ok` INFO 日志。无需任何环境变量覆盖。

### 手动验证(逐步)

`scripts/smoke-test.sh` 覆盖了完整链路:等 etcd 健康、启动 provider、断言 `/metrics` 有
`dubbo_*`、运行 consumer 断言回显、断言 Greet 计数 ≥ 10、`sleep 6` 后断言 `logs/` 里有日志文件
且 provider stdout 里有 `Greet` span。下面的步骤让你手动复核每种信号。请在**至少发起过一次
RPC**之后执行;curl 目标是 `127.0.0.1`,若 shell 导出了 HTTP 代理,先把 `127.0.0.1,localhost`
加进 `no_proxy`/`NO_PROXY`。

**Step 0 —— 起 etcd 并发起调用。** 终端 A 保持前台输出,span 会写到它的 stdout。

```bash
docker compose up -d          # 或 docker-compose up -d
go run ./provider             # 终端 A:长驻,stdout 有 provider span
```

终端 B:

```bash
go run ./consumer             # 发起 21 次 Greet 调用(1 次规范 + 20 次批量)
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

**Step 2 —— span 已输出到 stdout。** 等 batch exporter flush(约 5 秒),在终端 A 的输出里找
provider 侧 span(consumer 是一次性进程,它的 client span 不保证在退出前刷出)。每个 span 含
`"Name": "Greet"`、`rpc.system=apache_dubbo`、`rpc.service=com.example.GreetService`。
若用脚本方式运行,可查看 `scripts/smoke-test.sh` 捕获的 provider stdout。

**Step 3 —— 日志文件在磁盘上存在。**

```bash
ls logs/
head -1 logs/provider.log
grep '"msg":"greet ok"' logs/consumer.log | head -1
```

预期 —— 两个文件(`consumer.log  provider.log`),以及结构化 JSON 行;
`consumer.log` 里能看到 20 条 `greet ok` 日志:

```
consumer.log  provider.log
{"level":"info","time":"...","fileLine":"...","tag":"_app_def","msg":"ready",...}
{"level":"info","time":"...","fileLine":"...","tag":"_app_def","msg":"greet ok","i":1,"body":"Dubbo-Go caller #1"}
```

**Step 4 —— 后端容器无异常。**

```bash
docker compose ps        # 或 docker-compose ps
```

预期 —— 只有 etcd 一个容器 `Up`:

```
starter-dubbo-jsonrpc-etcd         Up
```

需要接真实 trace 后端(Jaeger、OTLP collector 等)时,把 `otel.tracing.exporter` 改成对应
exporter 并在 `conf/dubbogo.yaml` 里配置 endpoint 即可;本示例刻意只保留核心配置,真实后端栈见
[starter-otel/examples/observability-stack](../../../starter-otel/examples/observability-stack/)。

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
