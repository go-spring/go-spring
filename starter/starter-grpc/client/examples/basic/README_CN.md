# starter-grpc/client basic 示例

gRPC 客户端 starter 的最小用法：启动一个进程内 Echo 后端，配置一条
`spring.grpc-client.echo` 条目（经静态发现后端 `default` 解析 `echo`），注入它
注册的 `*starter-grpc/client.Client` 后发起一次直接调用。

IDL 与生成代码位于 `idl/echo.proto` 与 `idl/proto`，兄弟示例直接导入该包而不
各自复制一份。

其他主题见兄弟示例：`../discovery`（服务发现、负载均衡与实例驱逐/恢复/下线）、
`../governance`（出向超时/重试、熔断与限流热更新）。

## 运行

```bash
./check.sh
```

不需要 docker：后端在进程内启动，冒烟断言一次 Echo 往返成功。
