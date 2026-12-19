# starter-go-zero/rest 可观测性示例

[English](README.md) | [中文](README_CN.md)

展示 go-zero 在 REST server 上的两个内置 agent，全部由原生 `conf/api.yaml`
配置：

- Prometheus 中间件按 path、method、code 统计请求，prometheus agent 在独立
  端口暴露指标；
- trace 中间件为每个请求打开 server span，file batcher 把 span 以 JSON 写入
  文件，无需 collector。

starter 不把这些镜像成 key；它们是由原生配置打开的 go-zero 进程级能力。

## 配置

```yaml
Middlewares:
  Trace: true
  Log: true
  Prometheus: true

Prometheus:
  Host: 127.0.0.1
  Port: 9104
  Path: /metrics

Telemetry:
  Name: greet-observability
  Endpoint: traces/traces.json
  Batcher: file
  Sampler: 1.0
```

`Server` bean 只负责准备 span 文件目录、删掉上一次运行的文件并挂上
`/greet`；agent 本身由原生配置启动。

## 自断言内容

- 三次 `GET /greet` 成功；
- `http://127.0.0.1:9104/metrics` 包含
  `http_server_requests_code_total{...method="GET",path="/greet",code="200"}`；
- batcher 最终写出名为 `/greet`、带 trace id、span kind 为 server 的 span。

全部本地完成，无需 collector。

## 冒烟测试

```bash
./check.sh
```

示例自断言 metrics 与 span 并打印 `SMOKE OK`。
