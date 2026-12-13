# starter-gin 示例

两个配置实例，由一个 `RegisterFunc` bean 服务。这个 bean 拿到实例名，在 `Server.Engine()`
上挂该实例的路由与中间件；监听、超时与 TLS 仍由 starter 拥有。因为同一个 bean 服务两个条目，
两个条目都不需要 `register-func` 键。

## 功能

- **多实例**：`spring.gin.api` 在 :8001，`spring.gin.admin` 在 :8002
- **一个 `RegisterFunc`、按名派发**：bean 按传入的名字分支——`api` 挂路由与中间件，
  `admin` 只挂一个健康路由
- **路由**：`/echo/:name` 路径参数 + JSON 响应，`/greet` 查询参数 + JSON 响应
- **中间件**：只有 api 实例应用自己的 `X-App` 响应头
- **单个 `RegisterFunc` bean**：因为它是唯一的一个，`register-func` 留空即可；没有
  `RegisterFunc` bean 时 starter 不会创建 server

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter/starter-gin/example
go run . -manual
```

终端 2，执行验证命令：
```bash
curl http://localhost:8001/echo/gin
# -> {"message":"Hello, gin"}

curl 'http://localhost:8001/greet?name=world'
# -> {"message":"Hi, world"}

curl http://localhost:8002/health
# -> ok
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待自测完成；退出码 0 表示通过。
