# starter-iotdb driver 示例

[English](README.md) | [中文](README_CN.md)

展示逐实例的 Driver 扩展点：通过条目 `${driver}` 键选中的自定义 Driver bean
包裹内置 `DefaultDriver`。示例通过 `AnotherIoTDBDriver` 构建客户端，执行 HealthCheck
和一次 Tablet/Query 往返，并断言自定义 Driver 被调用。

> 需要 IoTDB 服务运行。`check.sh` 通过 docker compose 启动 IoTDB。

## 运行

```bash
./check.sh   # 冒烟测试
```
