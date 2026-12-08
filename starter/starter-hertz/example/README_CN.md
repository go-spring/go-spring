# starter-hertz 示例

应用自己导出 server，并通过传给 `StarterHertz.NewServer` 的 `RouterRegister` 挂载路由。

## 功能

- **路由**：`/echo/:name` 路径参数 + JSON 响应
- **路由**：`/greet` 查询参数 + JSON 响应
- **中间件**：应用自己的 `X-App` 响应头

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter/example
go run . -manual
```

终端 2，执行验证命令：
```bash
curl http://localhost:8003/echo/hertz
# -> {"message":"Hello, hertz"}

curl 'http://localhost:8003/greet?name=world'
# -> {"message":"Hi, world"}

curl -v http://localhost:8003/echo/hertz 2>&1 | grep -i x-app
# -> X-App: go-spring
```

验证完后 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待自检完成，退出码 0 表示通过。
