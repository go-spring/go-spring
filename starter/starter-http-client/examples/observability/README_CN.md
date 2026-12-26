# starter-http-client observability 示例

展示声明式 HTTP 客户端无需应用侧埋点即可产生的可观测信号：

- **链路传播** —— 启动客户端 span 后，starter 的 otelhttp 传输层自动注入 W3C
  `traceparent`；进程内后端将其回显，冒烟断言两端看到同一个 trace id。
- **Actuator + OTel** —— 导入 `starter-actuator` 与 `starter-otel` 即提供
  `/health`、`/readyz` 探针与 `/metrics` 运行时指标，并把客户端 span 与访问日志
  输出到 stdout。

## 运行

```bash
./check.sh
```

不需要 docker：后端在进程内启动。
