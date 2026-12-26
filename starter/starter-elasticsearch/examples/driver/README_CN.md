# starter-elasticsearch driver 示例

演示实例级 Driver 扩展点：由条目的 `${driver}` 键选中的自定义 Driver bean
包装内置 `DefaultDriver`。示例通过 `AnotherESDriver` 构建客户端，执行
HealthCheck 与 Index/Get，并断言自定义 Driver 被调用。

> 需要运行中的 Elasticsearch 服务。`check.sh` 会通过 docker compose 启动
> Elasticsearch。

## 运行

```bash
./check.sh   # 冒烟测试
```
