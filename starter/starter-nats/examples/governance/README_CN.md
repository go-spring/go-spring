# starter-nats governance 示例

展示通过 `source.FileSource` 从 `conf/*.properties` 读取出向治理规则，并在运行中
热更新到 NATS producer：超时/重试、熔断和限流。冒烟在应用运行期间改写规则文件，
断言新规则无需重启即可生效。

注意：核心 NATS 发布是交给连接后的单向动作，`Publisher.Publish` 立即返回，因此
超时无法让发布同步失败。超时/重试规则文件仍会接线并热加载，冒烟则断言限流和熔断
规则（熔断由关闭的连接触发，它会在受治理调用内同步失败）。

这里是治理规则热更新；普通应用配置热更新使用 `gs.Dync[T]` +
`gs.RefreshProperties`，由 `starter-config-*` 示例演示。

> 需要 NATS 服务运行。`check.sh` 通过 docker compose 启动 NATS。

## 运行

```bash
./check.sh
```
