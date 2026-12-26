# starter-redigo driver 示例

演示实例级 Driver 扩展点：由条目的 `${driver}` 键选中的自定义 Driver bean 从配置
文件输入（`spring.example.*`）取值，并通过内置 `DefaultDriver` 构建连接池。示例执行
PING 与 SET/GET、打印连接池计数，并断言自定义 Driver 被调用。

> 需要运行中的 Redis 服务。`check.sh` 会通过 docker compose 启动 Redis。

## 运行

```bash
./check.sh   # 冒烟测试
```
