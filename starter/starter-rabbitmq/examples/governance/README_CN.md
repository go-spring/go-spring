# starter-rabbitmq governance 示例

展示通过 `source.FileSource` 从 `conf/*.properties` 读取出向治理规则，并在运行中
热更新到 RabbitMQ producer：超时/重试、熔断和限流。冒烟在应用运行期间改写规则
文件，断言新规则无需重启即可生效。

注意：RabbitMQ 发布是交给 broker 的单向动作，`amqp091-go` 的
`PublishWithContext` 忽略 ctx，因此超时无法让发布同步失败。超时/重试规则文件仍会
接线并热加载，冒烟则断言限流和熔断规则（熔断由关闭的连接触发，它会在受治理调用内
同步失败）。

这里是治理规则热更新；普通应用配置热更新使用 `gs.Dync[T]` +
`gs.RefreshProperties`，由 `starter-config-*` 示例演示。

> 需要 RabbitMQ 服务运行。`check.sh` 通过 docker compose 启动 RabbitMQ。

## 运行

```bash
./check.sh
```
