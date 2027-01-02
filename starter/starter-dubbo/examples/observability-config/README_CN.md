# starter-dubbo 可观测性示例

一次 Triple 调用，用两种方式观测，全部通过 dubbo-go 原生的 `conf/dubbogo.yaml` 配置完成：
Prometheus 格式的 RPC 指标，以及 stdout OpenTelemetry exporter 写出的 span。示例在进程内自断言指标端点；
冒烟脚本在进程退出后断言已刷出的 span 输出。

[English](README.md) | [中文](README_CN.md)

## 验证

示例在三次成功、一次失败后断言 Prometheus 端点上的 dubbo RPC 计数，并刷出 span；
`check.sh` 断言输出里有 `Greet` span，且 server 与 exporter 的两个端口都已释放。
全过程不依赖外部后端。

## 学到什么

**1. 可观测就是原生配置。** starter 不装 filter、不装 exporter。`spring.dubbo.global.config-file`
把 `conf/dubbogo.yaml` 交给进程级 instance，`metrics:` 与 `otel.tracing:` 都是 dubbo-go 自己的键，
dubbo-go 再把能力克隆进它创建的每个 server。没有代码级的 option 钩子：文件是唯一路径。

**2. 打开指标会自动给两侧加 filter。** 指标启用后，metrics filter 会被自动追加到 provider 与 consumer 的
filter 链；在 `conf/dubbogo.yaml` 里对应 `metrics:` 块：

```yaml
metrics:
  enable: true
  protocol: prometheus
  port: 9091
  path: /metrics
  prometheus:
    exporter:
      enabled: true
```

v3.3.1 里 prometheus exporter 就由 `prometheus.exporter.enabled: true` 打开（没有额外参数）。
dubbo-go 为 exporter 起 HTTP server，在 `127.0.0.1:9091/metrics` 提供服务；它绑定的是 `":<port>"`，
所以端口对所有网卡可见。

**3. 指标名是 dubbo-go 自带的 RPC 指标。** 一次调用带有 `application_name`、`interface`、`method`、
`group`、`version` 等标签：

```
dubbo_provider_requests_total{application_name="greeter-observability",interface="greet.GreetService",method="Greet",...}
dubbo_provider_requests_succeed_total{...}
dubbo_provider_requests_failed_total{...}
dubbo_consumer_requests_total{...}
```

处理器返回普通 error 会变成 Triple 业务错误，provider 和 consumer 都会把它计入
`requests_failed_total`。示例发起四次调用（三次成功、一次被拒），然后断言指标名与
`interface="greet.GreetService"` 标签。

**4. 打开追踪会自动加两个 trace filter。** 在 `conf/dubbogo.yaml` 里打开 `otel.tracing:` 后，
dubbo-go 会自动追加 server 与 client 的 trace filter：

```yaml
otel:
  tracing:
    enable: true
    exporter: stdout
    propagator: w3c
    sample-mode: always
```

`exporter: stdout` 选择 stdout exporter。`always` 模式保留每一次调用；默认的 `ratio` 模式只采样一半。

**5. stdout exporter 为每个 span 写一份格式化 JSON。** span 名就是方法名（`"Name": "Greet"`），并带有
`rpc.system=apache_dubbo`、`rpc.service=greet.GreetService`、`rpc.method=Greet`，以及 client 或 server 的
span kind。冒烟脚本会 grep `"Name": "Greet"`；因为示例在返回前显式刷出 exporter（见下方边界），这个断言是
确定性的。

**6. client 继承 instance 的开关。** 冒烟 reference 建在 starter 的 `*client.Client` 上，而它由
`Instance.NewClient` 从同一份文件派生，指标与追踪已经开启，client span 进的是 instance 的 stdout
exporter。不需要任何 client 级 `SetClientMetrics` / `SetClientOtel`。

## 边界

- **trace exporter 必须显式刷出。** `stdouttrace` 使用批量 span processor。`smoke.Run` 和 dubbo-go 各装了
  一个 SIGTERM 处理器，哪个先结束并不保证，所以示例在测试末尾、打印成功标记之前调用
  `extension.GetTraceShutdownCallback()`。没有这一步，span 输出可能和进程退出竞争。
- **stdout 不是追踪后端。** 它只是让离线冒烟可以断言。要接 Jaeger、Zipkin 或 OTLP，换成对应 exporter
  option 并指向 collector，这些路径需要真实后端。
- **指标 exporter 没有 host 选项。** v3.3.1 绑定 `":<port>"`；生产环境请用网络策略隔离，或放在私有网卡上。
- **同一协议种类最多一个被服务的 server。** dubbo-go 把内部 health/reflection 服务存放在按协议种类
  名索引的进程级全局 map 里，所以本示例只服务一个 `tri` server；不同协议种类可以并存，完整边界见
  starter README。

## 代码结构

- `idl/greet.proto`：服务定义
- `main.go`：处理器，以及自断言
- `conf/app.properties`：唯一的实例，名为 `observe`

## 配置

```properties

spring.dubbo.global.config-file=conf/dubbogo.yaml
spring.dubbo.server.observe.addr=127.0.0.1:20010
spring.dubbo.server.observe.protocol=tri
```

```yaml
dubbo:
  application:
    name: greeter-observability
  metrics:
    enable: true
    protocol: prometheus
    port: 9091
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

## 手动验证

终端 1，启动服务并保持运行：

```bash
cd starter/starter-dubbo/examples/observability-config
go run . -manual
```

终端 2：

```bash
curl 127.0.0.1:9091/metrics | grep dubbo_      # RPC 指标
```

stdout exporter 在 provider 关闭时才写 span，所以 Ctrl+C 后回终端 1 看 JSON span 对象。

## 冒烟测试

```bash
./check.sh
```

示例发起三次成功调用和一次被拒调用，在 `127.0.0.1:9091/metrics` 上断言 provider 与 consumer 的指标名和
interface 标签，刷出 trace exporter，然后打印 `SMOKE OK`。`check.sh` 要求退出码为 0，grep stdout 里的
span 名，并确认优雅退出后 20010 与 9091 端口都已释放。不需要任何外部服务，退出码 0 表示通过。
