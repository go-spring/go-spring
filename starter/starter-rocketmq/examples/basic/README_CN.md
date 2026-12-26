# starter-rocketmq Example

starter-rocketmq 的基本用法：通过 messaging Publisher bean 发布消息，并经 consumer
server 消费回来。

> 需要 RocketMQ 服务运行。`check.sh` 通过 docker compose 启动 RocketMQ。
> 其他主题见同级示例：`../governance`（规则热更新）、`../observability`（actuator、
> OTel trace/metrics）。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 创建 topic 并运行发布/消费冒烟。
