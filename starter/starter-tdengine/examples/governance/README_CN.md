# starter-tdengine governance 示例

展示通过 `source.FileSource` 从 `conf/*.properties` 读取出向治理规则，并在运行中
热更新到正在使用的 TDengine 客户端：

- `conf/timeoutretry.properties` —— 超时：taosWS 不响应 context 取消，因此慢交换
  由 DSN 的 `readTimeout` 兜底，而不是由治理预算中断。治理层仍会在访问日志中把预算
  过期的调用标记为 `call_timeout`（`check.sh` 断言该日志）；Go 调用方拿到的则是
  驱动原始的读超时错误，因为 `chain.Run` 原样返回调用错误。
- `conf/breaker.properties` —— 熔断：阈值为 1 时一次超时失败就会打开熔断，下一次
  调用直接返回 `chain.ErrCircuitOpen`；推送新规则会重置熔断表。
- `conf/ratelimit.properties` —— 限流：运行中推送收紧的规则后，突发调用会部分返回
  `chain.ErrRateLimited`。

TDengine SQL 没有 sleep 函数，因此示例在 taosAdapter 前放了一个本地 TCP 代理，
冒烟在超时/熔断检查时打开它的延迟。规则的服务标签是客户端配置推导出的
`tdengine:127.0.0.1:16041`。

> 需要 TDengine 服务运行。`check.sh` 通过 docker compose 在独立的
> `gs-tdengine-governance` 项目下启动 TDengine。

## 运行

```bash
./check.sh
```
