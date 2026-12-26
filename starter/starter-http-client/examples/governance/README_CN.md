# starter-http-client governance 示例

展示通过 `source.FileSource` 从 `conf/*.properties` 读取出向治理规则，并在运行中
热更新到正在使用的声明式 HTTP 客户端：

- `conf/timeoutretry.properties` —— 超时/重试：收紧超时后慢调用超时失败
  （`chain.ErrCallTimeout` 或底层的 `context.DeadlineExceeded`）；恢复预算后同一
  调用重新成功。关闭重试时一次性 500 会使调用失败，开启一次重试后可以恢复。
- `conf/breaker.properties` —— 熔断：阈值为 1 时一次超时失败就会打开熔断，下一次
  调用直接返回 `chain.ErrCircuitOpen`；推送新规则会重置熔断表。
- `conf/ratelimit.properties` —— 限流：运行中推送收紧的规则后，突发调用会部分返回
  `chain.ErrRateLimited`。

该客户端遵循 context 取消，因此超时规则会及时中断慢调用。冒烟在应用运行期间
改写这些规则文件，证明规则无需重启即可生效。这里是**治理规则**热更新；普通应用
配置热更新使用 `gs.Dync[T]` + `gs.RefreshProperties`，由 `starter-config-*`
示例演示。

## 运行

```bash
./check.sh
```

不需要 docker：受治理保护的后端在进程内启动。
