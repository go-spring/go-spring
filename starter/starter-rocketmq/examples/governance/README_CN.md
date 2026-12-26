# starter-rocketmq governance 示例

展示通过 `source.FileSource` 从 `conf/*.properties` 读取出向治理规则，并在运行中
热更新到 RocketMQ producer：超时/重试、熔断和限流。冒烟在应用运行期间改写规则
文件，断言新规则无需重启即可生效。

这里是治理规则热更新；普通应用配置热更新使用 `gs.Dync[T]` +
`gs.RefreshProperties`，由 `starter-config-*` 示例演示。

> 需要 RocketMQ 服务运行。`check.sh` 通过 docker compose 启动 RocketMQ。

## 运行

```bash
./check.sh
```
