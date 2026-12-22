# starter-kafka Example

演示 starter-kafka 的 Kafka 消息生产与消费。

## 功能验证

- **消息发布**：向 Kafka topic 发送消息
- **消息消费**：从 Kafka topic 消费消息并验证内容

> 需要 Kafka 服务运行。`check.sh` 通过 docker compose 启动 Kafka。

## 手动验证

需要先启动 Kafka：
```bash
# 启动 Kafka
docker compose up -d

# 等待 Kafka 就绪
sleep 10

# 运行示例（manual 模式，保持运行）
cd starter/starter-kafka/examples/basic
go run . -manual
```

启动后示例会打印手动模式提示并保持运行，运行期间可用 `curl http://127.0.0.1:9370/readyz` 检查就绪状态。不带 `-manual` 时自测会自动运行，通过后打印 `SMOKE OK` 并退出。

服务保持运行，可以用对应 CLI 工具验证。`Ctrl+C` 退出服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 docker compose 启动 Kafka，运行示例并验证消息，退出码 0 表示通过。
