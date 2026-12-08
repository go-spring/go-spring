# starter-goframe/http Example

演示 starter-goframe/http 的 HTTP 服务路由。

应用自己导出 server bean，并通过传给 `NewServer` 的 `ServiceRegister` 绑定路由；
组件本身不带中间件、日志桥或服务注册。

## 功能验证

- **路由**：`/hello` 端点返回 "Hello World!"

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter-goframe/http/example
go run . -manual
```

终端 2，执行验证命令：
```bash
curl http://127.0.0.1:8000/hello
# -> Hello World!
```

验证完成后 `Ctrl+C` 退出服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待其自测完成，退出码 0 表示通过。