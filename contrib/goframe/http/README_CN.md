# goframe — HTTP(Go-Spring 风格)

[English](README.md) | [中文](README_CN.md)

一个 [GoFrame](https://goframe.org) `Hello` 示例:先用 `gf init` 生成脚手架,
再改造成 Go-Spring 的启动与配置方式 —— 由 `gs.Run()` 驱动生命周期,starter 把 goframe
的 `*ghttp.Server` 注册为一个 `gs.Server` bean,监听地址取自
`conf/app.properties`,而不是 `manifest/config/config.yaml`。

在此基础上接入 **etcd 注册中心**做真实的**服务注册与发现**:provider 启动时把
`goframe.hello` 注册进 etcd;consumer 不知道 provider 的 host:port,而是通过
goframe `gclient` 的 discovery 中间件从同一 etcd 解析出可用地址再发起调用。
这体现了 goframe `gsvc` 层标榜的微服务治理能力,而非早期的直连示例。

这是 **HTTP** 协议版本。GoFrame 的 gRPC 走的是另一种 server(`grpcx.GrpcServer`
而非 `*ghttp.Server`)、另一条代码生成链(`protoc` 而非 `gf gen ctrl`),因此
两个协议被拆到两个平级子模块中。gRPC 版本见 [`../grpc`](../grpc)。

server 生命周期已不再在这里手写:它放进了可复用的
[`starter-goframe/http`](../../../starter/starter-goframe) starter,它为每个配置的实例
(`spring.goframe-http.api.*`)注册一个 `gs.Server` bean。应用只贡献一个 `Driver`
bean(`providerDriver`,`provider/handler.go`,由实例的 `driver` 键选中):它的构造函数
注入 `goframe.provider.registry.etcd`,并在任何 server 构建之前装好 goframe registry
(`gsvc.SetRegistry`);它的 `CreateServer` 通过 `Server.HTTP()` 把示例路由挂到 starter
的标准装配上,并在 `/` 路由组上挂载响应包装中间件(`ghttp.MiddlewareHandlerResponse`);链路追踪交给 [`starter-otel`](../../../starter/starter-otel)。

## 拓扑

```
                ┌──────────────┐
   register     │     etcd     │   discover
  ┌────────────▶│  :2379       │◀────────────┐
  │             └──────────────┘             │
  │ goframe.hello                            │ 解析 provider 地址
  │ → http://<host>:8000                     │
┌─┴──────────┐                        ┌──────┴─────┐
│  provider  │◀───────── HTTP ────────│  consumer  │
│ gs.Run()   │      GET /hello        │  一次性调用 │
│ :8000      │──────────────────────▶│  断言后退出 │
└────────────┘     "Hello World!"     └────────────┘
```

## 目录结构

```
contrib/goframe/http/
├── provider/main.go              # gs.Run() + 空导入 starter-otel;长驻并注册到 etcd
├── provider/handler.go           # providerDriver bean:设置 etcd registry,在 Server.HTTP() 上挂 HandlerResponse 与路由;手写 HelloController
├── consumer/main.go              # 通过 etcd 发现 provider,调用并断言后退出
├── conf/app.properties           # provider 配置(${spring.goframe-http.api.<name>} + ${spring.observability})
├── scripts/gen-code.sh           # 空操作:handler 手写,无 IDL 代码生成
├── docker-compose.yml            # 本地 etcd + 可观测后端(Jaeger/Loki/Promtail)
├── docker/promtail-config.yml    # Promtail 配置(tail ./logs 推送到 Loki)
└── scripts/smoke-test.sh         # 冒烟脚本:起后端+provider,跑 consumer,断言调用 + 日志落盘,自动清理
```

原先放在 `provider/server.go` 里的 `GoFrameServer` 适配器(`gs.Server` +
`Config`)现在住进了 `starter-goframe/http`;glog 桥接与指标端点已随之去掉
(goframe 的 `glog` 写自己的日志,也不再暴露 `/metrics`),所以
`provider/server.go`、`provider/logbridge.go` 已从本示例中删除。

## 如何生成

```bash
# 工具(一次性)
go install github.com/gogf/gf/cmd/gf/v2@latest

# 生成单仓库脚手架(拆分成 HTTP/gRPC 两个子模块时,module 名改为
# go-spring.org/goframe/http)。
gf init goframe -g go-spring.org/goframe/http
```

原始 `gf init` 脚手架(`api/`、`internal/`、`manifest/`、`resource/` 目录及
`gf gen ctrl` 生成的 controller)已被**移除**,改用与其它协议示例一致的扁平
`provider/{main,handler}.go` 布局。Hello handler 现在手写在
`provider/handler.go` 中;Go-Spring 改造的部分只有*配置、启动和服务发现方式*。

## 改造:原生 goframe → Go-Spring + 注册发现

| 关注点   | goframe 脚手架                                       | Go-Spring 版本                                                           |
| -------- | ---------------------------------------------------- | ------------------------------------------------------------------------ |
| 启动     | `cmd.Main.Run()` → `main()` 中 `s.Run()` 阻塞        | starter-goframe/http 的 server 实现 `gs.Server`,由 `gs.Run()` 驱动 Run/Stop |
| 建 server| `internal/cmd` 中直接调用 `g.Server()`               | starter-goframe 为每个 `spring.goframe-http.api.<name>` 实例注册一个 `gs.Server` bean |
| 路由     | `internal/cmd` 中直接 `s.Group(...)`                 | 由 app 的 `providerDriver.CreateServer` 挂到 starter 的 `Server.HTTP()` 上 |
| 配置来源 | `manifest/config/config.yaml`,由 `g.Cfg()` 隐式加载 | `conf/app.properties`,通过 `value:"${...}"` 标签在 `${spring.goframe-http.api.<name>}` 下绑定 |
| 服务注册 | 无(直连)                                          | 设置了 `goframe.provider.registry.etcd` 时,app 的 `providerDriver` bean 调用 `gsvc.SetRegistry(etcd.New(addr))` |
| 服务发现 | consumer 硬编码 `http://localhost:8000/hello`        | consumer `g.Client().Discovery(etcd.New(addr)).Get(ctx, "http://<name>/hello")` |
| 关停     | `s.Run()` 自持信号处理                               | 由 Go-Spring 协调优雅关停(SIGTERM → `Stop()`,注销 etcd 注册)          |

适配器现在住在 `starter-goframe/http`,不在本示例里。`ghttp.Server` 在构造时会
读取一次 `gsvc.GetRegistry()`(见 `ghttp_server.go` 中的
`registrar: gsvc.GetRegistry()`),因此 `providerDriver` bean 在自己的构造函数里
安装 etcd registry,它一定先于 starter 构建 server 执行。`s.Start()` 非阻塞,所以 `Run` 阻塞在一个 done channel 上,
由 `Stop()` 关闭以把控制权交回 Go-Spring 的关停流程,后者进一步触发
`s.Shutdown()` 与 etcd 注销。

consumer 侧不知道 provider 的 host:port:它把同一 etcd 地址加上服务名
(`goframe.hello`,与 `conf/app.properties` 中的 `spring.goframe-http.api.name`
一致)传给 `gclient`,其内置的 `Discovery` 中间件会把 `r.URL.Host` 视作服务名并
从 etcd 中解析出真实地址。

## 注册中心的选择

本示例统一使用 **etcd**,便于与其他 contrib 示例横向对比。
`github.com/gogf/gf/contrib/registry/*` 同样提供 **Nacos**、**ZooKeeper** 与
**Polaris** 适配器,均满足同一个 `gsvc.Registry` 接口:把
`github.com/gogf/gf/contrib/registry/etcd/v2` 换成
`.../registry/nacos/v2` / `.../registry/zookeeper/v2` / `.../registry/polaris/v2`,
再相应地改 `goframe.registry.etcd` 即可。选用 Nacos 时还能通过其自带的
`:8848/nacos` 控制台直接查看已注册服务。

## 配置

```properties
# 关闭 Go-Spring 内置 HTTP server,由 goframe *ghttp.Server 独占端口。
spring.http.server.enabled=false

# 构建该实例的 Driver bean;providerDriver 由 provider/handler.go 提供。
spring.goframe-http.api.driver=providerDriver

# goframe *ghttp.Server 监听地址。
spring.goframe-http.api.addr=:8000

# provider 注册使用的服务名;consumer 从 etcd 中按此名解析地址。
spring.goframe-http.api.name=goframe.hello

# etcd 注册中心地址,与 docker-compose.yml 一致。留空则为普通 server,客户端直连。
goframe.provider.registry.etcd=127.0.0.1:2379

# starter-otel:安装全局 OTel TracerProvider,ghttp 会自动基于它埋点。没有接指标
# 管道,所以 starter-otel 的 metrics 保持关闭。
spring.observability.service-name=goframe.hello
spring.observability.trace.exporter=otlp-http
spring.observability.trace.endpoint=127.0.0.1:4318
spring.observability.metrics.exporter=none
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
Response from discovered provider: Hello World!
```

或一键冒烟(自动起 etcd + provider、跑 consumer、清理):

```bash
bash scripts/smoke-test.sh
```

## 可观测

**链路**走 [`starter-otel`](../../../starter/starter-otel)(安装全局 OTel
`TracerProvider`,goframe 的 `ghttp` 自动基于它埋点)。**指标**没有接线:组件不
暴露 `/metrics` 端点。**日志**:goframe 的 `glog` 不再桥接进 go-spring,写自己的
日志;只有应用的 go-spring 日志走 `log` 管道。只对 **provider** 埋点,consumer
保持裸客户端,与 dubbo-go / go-zero 示例一致。后端栈(Jaeger/Loki/Promtail)
定义在 `docker-compose.yml`。

| 信号   | 产生方                                                       | 后端            | 查看位置                                              |
| ------ | ------------------------------------------------------------ | --------------- | ----------------------------------------------------- |
| 链路   | `starter-otel` 全局 `TracerProvider` → OTLP/HTTP `127.0.0.1:4318` | Jaeger     | UI http://127.0.0.1:16686(服务 `goframe.hello`)      |
| 日志   | go-spring `log` FileLogger(`logs/` 下)                        | Loki(Promtail) | Loki HTTP API,端口 `:3100`                            |

### 工作原理

provider 跑在**宿主机**上(`scripts/smoke-test.sh` 编译并运行),后端都跑在
**容器**里(`docker-compose.yml`)。

- **链路 —— push,经 starter-otel。** 空导入 `starter-otel`(`provider/main.go`
  中的 blank import)会根据 `${spring.observability.trace}` 安装全局 OTel
  `TracerProvider` —— 这里是 `otlp-http` 到 Jaeger `:4318`。全局设好后,
  **ghttp 自动对每个请求埋点**,无需逐 server 接线。
- **日志 —— tail。** 根 `FileLogger`(JSONLayout,`conf/app.properties`)把每条
  go-spring 事件写成一行结构化 JSON 到 `../logs/provider.log`。该 `logs/` 目录被
  bind-mount 进 Promtail,由其 tail 后推送到 Loki `:3100`。

数据是否最终可在 Jaeger/Loki 查到属于手动步骤。栈起好且至少调用一次后:

```bash
# 链路 —— 首次请求后服务出现在 Jaeger
open http://127.0.0.1:16686        # 服务:goframe.hello
```
