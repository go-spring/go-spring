# dubbo-go — Triple(Go-Spring 风格)

[English](README.md) | [中文](README_CN.md)

一个由 **protobuf** IDL 通过 `protoc-gen-go-triple` 生成的
[Dubbo-go](https://dubbo.apache.org/zh-cn/overview/mannual/golang-sdk/)
`GreetService` 示例,并通过可复用的 **starter-dubbo** 库以 Go-Spring 的方式装配:
provider 提供 `Server` bean,`spring.dubbo.global.config-file` 指向原生
`dubbogo.yaml`(应用身份、etcd 注册中心、metrics 与 tracing 都在文件里配置),
`smoke.Run()` 驱动条目对应的 `gs.Server` bean 的生命周期。`docker-compose.yml`
只拉起 etcd;metrics 由 dubbo-go 的 Prometheus exporter 在本地暴露，trace 经 stdout
exporter 写到进程输出，日志写到 `logs/` 下的 JSON 文件。

采用 **Triple** 协议 —— Dubbo 在 Go 上的旗舰协议,基于 protobuf-over-HTTP/2,
与 gRPC 线格式兼容;并接入 **etcd 注册中心**做真实的**服务注册与发现**:
provider 启动时把 `greet.GreetService` 注册进 etcd;consumer 不知道 provider
的 host:port,而是从同一 etcd 解析出可用地址再发起调用。这体现的是 Dubbo
标榜的微服务治理能力,而非早期的无注册中心直连。

本示例与经典 Dubbo/Hessian2 版本 [`../classic-dubbo`](../classic-dubbo) 互为补充。dubbo-go v3
推荐使用 Triple;Hessian2 仍保留用于与 Java Dubbo 服务互通。

这是一个**可运行示例**,并非可复用的 starter 模块。

## 验证

smoke 脚本只拉起 etcd，启动 provider 和 consumer，断言经 etcd 发现的 Triple 往返、
`/metrics` 输出 dubbo 指标且请求计数随批量调用增长、日志文件写入 `logs/`、trace span
输出到 provider 的 stdout。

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
│ smoke.Run │      Greet(name)       │  一次性调用 │
│ :20000     │──────────────────────▶│  断言后退出 │
└────────────┘       echo name        └────────────┘
```

## 目录结构

```
starter/starter-dubbo/examples/observability-stack/
├── idl/
│   ├── greet.proto             # Protobuf IDL
│   ├── gen.sh                  # 从 IDL 重新生成 idl/proto/*.go
│   └── proto/
│       ├── greet.pb.go             # protoc 生成的消息(请勿手改)
│       └── greet.triple.go         # Triple 生成的桩代码(请勿手改)
├── provider/handler.go      # GreetProvider
├── provider/main.go         # Server bean(服务注册)+ smoke.Run(),长驻并注册到 etcd
├── provider/conf/app.properties  # provider 配置(server 条目、日志文件、原生文件指针)
├── consumer/main.go         # gs 装配的消费方:starter 的 *client.Client + 一个 reference bean;断言后退出
├── consumer/conf/app.properties  # consumer 配置(日志文件 + 原生文件指针)
├── consumer/conf/dubbogo.yaml    # 应用名 + etcd 注册中心 + consumer metrics/tracing
├── docker-compose.yml       # 本地 etcd
└── scripts/smoke-test.sh    # 冒烟脚本:起 etcd+provider,跑 consumer,断言后自动清理
```

## 如何生成

```bash
# 工具(一次性)
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install github.com/dubbogo/protoc-gen-go-triple/v3@latest

# 从 IDL 生成消息 + Triple 桩代码(或直接执行 ./idl/gen.sh)
protoc --proto_path=idl \
  --go_out=paths=source_relative:./idl \
  --go-triple_out=paths=source_relative:./idl \
  idl/greet.proto
```

生成器会在 `idl/` 下产出 `greet.pb.go` 和 `greet.triple.go`;`idl/` 由
provider 与 consumer 共享。重新执行 `./idl/gen.sh` 只会再生成这两个文件,不会覆盖
改造后的业务代码。

> 注意:在 `runtime.Version()` 带实验后缀(如 `go1.26.1-X:jsonv2`)的 go1.26
> 工具链上,`protoc-gen-go-triple` v3.0.3 会在解析版本时 panic。需从源码重新
> 编译,并把版本串截断为纯数字部分。

## 改造:原生 Dubbo-go → Go-Spring + 注册发现

| 关注点   | Dubbo-go 脚手架                            | Go-Spring 版本                                                            |
| -------- | ------------------------------------------ | ------------------------------------------------------------------------- |
| 启动     | `main()` 中 `srv.Serve()` 阻塞             | starter 为每个实例注册一个 `gs.Server` bean,由 `smoke.Run()` 驱动 Run/Stop |
| handler  | `RegisterGreetServiceHandler(svr, &impl)`  | 应用自己的 `Server` bean,由它注册服务 |
| 是否启用 | 总是开启                                   | 每个 `spring.dubbo.server.<name>` 条目一个 `gs.Server` bean(`addr`、`protocol`) |
| 端口     | 写死的默认值                               | 取自 `conf/app.properties` 的 `${spring.dubbo.server.api.addr}` |
| 服务注册 | 无(直连)                                | `conf/dubbogo.yaml` 的 `registries:` → 注册进 etcd |
| 服务发现 | consumer `WithClientURL("host:port")` 直连 | starter 的 `*client.Client` + 一个 reference bean,按接口名从 etcd 解析地址 |
| 关停     | 进程自持                                   | 由 Go-Spring 协调退出(SIGTERM → `Stop()` 让 `Run` 返回);starter 关掉了 dubbo-go 的内部信号处理器,上游注销/排空不执行,边界见 starter README |

`gs.Server` 适配器位于可复用的 **starter-dubbo** 模块,这是关键:Dubbo-go 的
`Serve()` 会绑定监听端口、把 provider 注册进 etcd 后永久阻塞,因此 starter 将其
放到一个仅在 `sig.TriggerAndWait()` 之后启动的 goroutine 中运行,`Run` 则阻塞在
一个 done channel 上,由 `Stop()` 关闭它,把控制权交回 Go-Spring 的关停流程。

provider 与 consumer 各自在自己的 `conf/dubbogo.yaml` 里配置 `registries:`(etcd 地址);
consumer 不配置 provider 地址:`greet.GreetService` 这个接口名由 Triple 生成的桩代码内置,
Dubbo 据此在 etcd 中查到一个存活的 provider 并调用。Triple 有代码生成的桩,因此
consumer 在 starter 提供的 `*client.Client` 上构造桩(`greet.NewGreetService(cli)`),直接调用
`svc.Greet(ctx, req)` —— 不同于 Hessian2 兄弟目录那种反射式的 `conn.CallUnary`。
## 注册中心的选择

本示例统一用 **etcd** 便于与其他示例横向对比。Dubbo-go 原生同样支持
**Nacos**、**ZooKeeper**、**Polaris** 等:把 `provider/conf/dubbogo.yaml` 与
`consumer/conf/dubbogo.yaml` 的 `registries:` 块换成对应的 `protocol`(如 `nacos`、
`zookeeper`、`polaris`)和 `address` 即可(`../discovery-*` 各有一个示例)。选用 Nacos 时还能
通过其自带的 `:8848/nacos` 控制台直接查看已注册的服务列表。

## 配置

provider 与 consumer 各自持有 `conf/app.properties`(分别在 `provider/conf/`、
`consumer/conf/`);启动时各进程 chdir 到自己的目录(见 `main.go`)加载各自的
配置文件。两者共用注册中心、应用名与 tracing 设置,只在会冲突的地方(metrics
端口、日志文件)取不同字面量,因此无需任何运行时环境变量覆盖。下方片段取自
provider 的配置。

```properties

# 地址与协议都必须显式配置,server 才会启动。
spring.dubbo.server.api.addr=127.0.0.1:20000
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

provider 与 consumer 的 `conf/dubbogo.yaml` 里对应配置如下(consumer 的 `port` 是 `9091`):

```yaml
dubbo:
  application:
    name: triple-demo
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
dubbo_provider_requests_total{application_name="triple-demo",group="",interface="greet.GreetService",method="Greet",version="",...} 21
```

**Step 2 —— span 已输出到 stdout。** 等 batch exporter flush(约 5 秒),在终端 A 的输出里找
provider 侧 span(consumer 是一次性进程,它的 client span 不保证在退出前刷出)。每个 span 含
`"Name": "Greet"`、`rpc.system=apache_dubbo`、`rpc.service=greet.GreetService`。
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
starter-dubbo-observability-stack-etcd         Up
```

需要接真实 trace 后端(Jaeger、OTLP collector 等)时,把 `otel.tracing.exporter` 改成对应
exporter 并在 `conf/dubbogo.yaml` 里配置 endpoint 即可;本示例刻意只保留核心配置,真实后端栈见
[starter-otel/examples/observability-stack](../../../starter-otel/examples/observability-stack/)。
