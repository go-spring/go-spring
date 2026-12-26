# starter-nats Example

starter-nats 的基本用法：通过 messaging Publisher bean 发布 pub/sub 和队列组消息，
由 consumer server 消费，并演示一个应用级 middleware bean。

> 需要 NATS 服务运行。`check.sh` 通过 docker compose 启动 NATS。
> 其他主题见同级示例：`../governance`（规则热更新）、`../observability`（actuator、
> OTel trace/metrics）。

## 冒烟测试

```bash
./check.sh
```
