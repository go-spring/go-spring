# starter-go-zero/zrpc 可观测性示例

[English](README.md) | [中文](README_CN.md)

展示 go-zero 在 zrpc server 上的两个内置 agent，全部由原生
`conf/greet.yaml` 配置：

- Prometheus 中间件按 method、status、caller 统计调用，prometheus agent 在
  独立端口暴露；
- trace 中间件打开 client 与 server span，file batcher 以 JSON 写入文件，
  无需 collector。

`Server` bean 只负责准备 span 文件目录、删除上次运行的文件并注册服务；agent
与中间件开关都是原生配置：

```yaml
Middlewares:
  Trace: true
  Prometheus: true

Prometheus:
  Host: 127.0.0.1
  Port: 9103
  Path: /metrics

Telemetry:
  Name: greet-observability-rpc
  Endpoint: traces/traces.json
  Batcher: file
  Sampler: 1.0
```

## 自断言内容

- 成功调用与拒绝调用在两侧、两种状态码下都被计数；
- 同一个 trace 同时包含 client span 与 server span，且拒绝调用被标记为
  error。

全部本地完成，无需 collector。

## 冒烟测试

```bash
./check.sh
```
