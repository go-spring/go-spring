# starter-hertz 示例

一个配置实例，路由与中间件由单个 `RegisterFunc` bean 挂载。这个 bean 拿到实例名，在
`Server.Hertz()` 上挂载全部内容；监听、超时与 TLS 由 starter 拥有。单个 `RegisterFunc` bean
服务唯一的实例，因此条目不需要 `register-func` 键。

## 功能

- **实例**：`spring.hertz.api` 在 :8003
- **`RegisterFunc`**：bean 在 `Server.Hertz()` 上挂路由与应用自己的中间件
- **路由**：`/echo/:name` 路径参数 + JSON 响应，`/greet` 查询参数 + JSON 响应
- **中间件**：应用自己的 `X-App` 响应头
- **没有 bean 就没有 server**：没有 `RegisterFunc` bean 时 starter 不会创建 server

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter/starter-hertz/example
go run . -manual
```

终端 2，执行验证命令：
```bash
curl http://localhost:8003/echo/hertz
# -> {"message":"Hello, hertz"}

curl 'http://localhost:8003/greet?name=world'
# -> {"message":"Hi, world"}
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待自测完成；退出码 0 表示通过。
