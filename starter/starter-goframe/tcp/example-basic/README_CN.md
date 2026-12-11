# starter-goframe/tcp 示例

一个 goframe 原生 TCP 实例。它由 `spring.goframe-tcp.api.driver` 键所指定的 `Driver` bean
装配，starter 本身不绑定任何 handler。

## 功能

- **自定义 Driver**：`apiDriver` 内嵌 `DefaultDriver`，在 `Server.TCP()` 上绑定行处理函数
- **双向回声**：一次写入两行，同一连接上按顺序返回两行
- **业务错误路径**：保留行 `fail` 返回 `ERROR: refused`
- **优雅停机**：`gs.RunSmoke` 返回后，示例会拨号该端口，端口未关闭则失败

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter/starter-goframe/tcp/example-basic
go run . -manual
```

终端 2：
```bash
printf 'ping\nfail\n' | nc 127.0.0.1 8003
# -> ping
# -> ERROR: refused
```

按 Ctrl+C 停止，示例随后检查监听端口已关闭。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待其自测完成，退出码 0 表示通过。不需要外部服务。
