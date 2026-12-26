# starter-grpc-client governance 示例

展示通过 `source.FileSource` 从 `conf/*.properties` 读取出向治理规则，并在运行中
热更新到正在使用的 gRPC 客户端。规则针对连接的真实服务标签 `grpc:echo`
（即 `StarterGRPCClient.GovernLabel("echo")` 注册的标签）：示例安装一个一元拦截器，
通过 `runtime.ExecutorFor("grpc", label, ...)` 让每个 RPC 都走与其他客户端
starter 相同的出向执行器。

- `conf/timeoutretry.properties` —— 超时/重试：收紧超时后慢 RPC 超时失败
  （`chain.ErrCallTimeout` 或底层的 `context.DeadlineExceeded`）；恢复预算后同一
  调用重新成功。关闭重试时一次性 `Unavailable` 会使 RPC 失败，开启一次重试后可以
  恢复。
- `conf/breaker.properties` —— 熔断：阈值为 1 时一次超时失败就会打开熔断，下一次
  RPC 直接返回 `chain.ErrCircuitOpen`；推送新规则会重置熔断表。
- `conf/ratelimit.properties` —— 限流：运行中推送收紧的规则后，突发调用会部分返回
  `chain.ErrRateLimited`。

冒烟在应用运行期间改写这些规则文件，证明规则无需重启即可生效。这里是**治理规则**
热更新；普通应用配置热更新使用 `gs.Dync[T]` + `gs.RefreshProperties`，由
`starter-config-*` 示例演示。

不需要 docker：Echo 后端在进程内启动。

兄弟示例：`../basic`（最小直接调用）与 `../discovery`（服务发现、负载均衡与
实例驱逐/恢复/下线）。

## 运行

```bash
./check.sh
```
