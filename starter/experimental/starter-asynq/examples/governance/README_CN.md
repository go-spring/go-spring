# starter-asynq governance 示例

展示通过 `source.FileSource` 从 `conf/*.properties` 读取出向治理规则，并在运行中
热更新到正在使用的 Asynq 生产者：

- `conf/timeoutretry.properties` —— 超时/重试：极小的超时会让入队上下文在触达 Redis
  前就过期，调用返回 `chain.ErrCallTimeout`；恢复规则后调用重新成功。
- `conf/breaker.properties` —— 熔断：阈值为 1 时一次超时失败就会打开熔断，下一次
  入队直接返回 `chain.ErrCircuitOpen`；推送新规则会重置熔断表。
- `conf/ratelimit.properties` —— 限流：运行中推送收紧的规则后，突发调用会部分返回
  `chain.ErrRateLimited`。

冒烟在应用运行期间改写这些规则文件，证明规则无需重启即可生效；worker 同时运行，
基线入队也验证了完整往返。这里是**治理规则**热更新；普通应用配置热更新使用
`gs.Dync[T]` + `gs.RefreshProperties`，由 `starter-config-*` 示例演示。

> 需要 Redis 服务运行。`check.sh` 通过 docker compose 启动 Redis。

## 运行

```bash
./check.sh
```
