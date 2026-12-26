# starter-oauth2-client observability 示例

展示 OAuth2 客户端无需应用侧埋点即可产生的可观测信号：

- **链路** —— 通过 `HTTPClient()` 发出的调用运行在 resilience/observe 执行器与
  客户端 `otelhttp` 传输层之下，客户端 span 导出到 stdout；访问日志由同一个出向
  执行器写出。
- **Actuator + OTel** —— 导入 `starter-actuator` 与 `starter-otel` 即提供
  `/health`、`/readyz` 探针与 `/metrics` 运行时指标（`go_goroutine_count`），
  不需要应用侧埋点。

示例在进程内启动授权服务器（:9411）与受保护资源（:9412），不需要外部身份
provider 或 docker。

兄弟示例：`../basic`（最小客户端用法）与 `../governance`（超时/重试与熔断热更新）。

## 运行

```bash
./check.sh
```

冒烟断言受保护调用成功、actuator 探针 UP、指标已暴露且 stdout 有 span 输出。
