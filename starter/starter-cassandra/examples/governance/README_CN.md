# starter-cassandra governance 示例

展示通过 `source.FileSource` 从 `conf/*.properties` 读取出向治理规则，并在运行中
热更新到正在使用的 Cassandra 客户端：

- `conf/timeoutretry.properties` —— 超时/重试：收紧超时后慢查询超时
  （`chain.ErrCallTimeout` 或 `context.DeadlineExceeded`；gocql 遵循 context
  取消）；恢复预算后慢查询重新成功。
- `conf/breaker.properties` —— 熔断：阈值为 1 时一次超时失败就会打开熔断，下一次
  调用直接返回 `chain.ErrCircuitOpen`；推送新规则会重置熔断表。
- `conf/ratelimit.properties` —— 限流：运行中推送收紧的规则后，突发调用会部分返回
  `chain.ErrRateLimited`。

CQL 没有 sleep 语句，因此示例在节点前放了一个本地 TCP 代理，冒烟在超时/熔断检查
时打开它的延迟。规则的服务标签是客户端配置推导出的 `cassandra:127.0.0.1:19042`。

> 需要 Cassandra 服务运行。`check.sh` 通过 docker compose 在独立的
> `gs-cassandra-governance` 项目下启动 Cassandra。

## 运行

```bash
./check.sh
```
