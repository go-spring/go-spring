# starter-goframe/tcp 示例

一个 goframe 原生 TCP 实例，由单个 `RegisterFunc` bean 服务。这个 bean 拿到实例名，在
`Server.TCP()`（即原生 `*gtcp.Server`）上绑定示例的行处理函数；starter 拥有监听与生命周期。
单个 `RegisterFunc` bean 服务唯一的实例，因此条目不需要 `register-func` 键。

## 功能

- **`RegisterFunc`**：bean 通过 `SetHandler` 在 `Server.TCP()` 上绑定行处理函数
- **双向回声**：一次写入两行，同一连接上按顺序返回两行
- **业务错误路径**：保留行 `fail` 返回 `ERROR: refused`
- **优雅停机**：`gs.RunSmoke` 返回后，示例会拨号该端口，端口未关闭则失败
- **没有 bean 就没有 server**：没有 `RegisterFunc` bean 时 starter 不会创建 server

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
