# starter-grpc/client discovery 示例

展示基于服务发现的客户端负载均衡适配器。示例在进程内启动三个 Echo 后端，
通过动态发现后端发布地址，并驱动 `spring.grpc-client.echo` 条目注册的 gRPC 客户端：

- **均匀分布** —— 轮询把请求均匀分散到三个实例。
- **熔断驱逐 + 恢复** —— 开始报错的后端会在几次请求内被挂起，恢复并等待冷却
  时间结束后重新放行。
- **下线实例** —— 从发现中移除并停掉一个后端后，流量会无错误地绕开它。

冒烟使用该条目的真实治理标签 `grpc:echo`
（`StarterGRPCClient.GovernLabel("echo")`）配置短冷却驱逐策略。兄弟示例：
`../basic`（最小直接调用）与 `../governance`（超时/重试、熔断与限流热更新）。

## 运行

```bash
./check.sh
```

不需要 docker：三个后端都在进程内启动。
