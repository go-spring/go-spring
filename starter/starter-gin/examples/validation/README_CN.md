# starter-gin Example

单实例，handler 用 gin 自己的机制绑定并校验请求。**starter 不做任何校验**：绑定
（`c.ShouldBindJSON`、`c.ShouldBindQuery`）和结构体 tag（`json`/`form`、`binding`）都是框架的，
写在 `Driver` 里。校验失败时返回 400 JSON，并指名出错的字段。

## 验证

`check.sh` 在进程内运行示例，示例从外部断言每种情况：合法订单通过；缺 `item`、`count` 越界各自被拒
且指名字段；格式错误的 JSON 作为解码错误被拒；查询路由拒绝缺失的 `name`。`check.sh` 要求
`SMOKE OK` marker，最后确认监听端口已释放。

## 功能

- **body 绑定 + 校验**：`POST /orders` 接收 `{"item","count"}`；规则（`required`、`min`/`max`、
  `gt`/`lte`）写在结构体 tag 上
- **query 绑定 + 校验**：`GET /greet?name=` 必须带 `name`
- **字段级 400 响应**：`{"error":"validation failed","fields":[{"field":"item","rule":"required"}]}`
- **区分解码错误**：格式错误的 JSON 同样是 400，但报的是 `{"error":"invalid request",...}`，
  而不是字段失败

## 按框架的错误类型分支

规则失败时 gin 的绑定返回 `validator.ValidationErrors`，handler 不去解析错误消息字符串：

```go
var verrs validator.ValidationErrors
if !errors.As(err, &verrs) {
	c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request", "detail": err.Error()})
	return false
}
for _, fe := range verrs {
	fields = append(fields, fieldError{Field: wireName(req, fe.Field()), Rule: fe.Tag()})
}
```

`fe.Field()` 是 Go 字段名（`Item`）；`wireName` 按结构体 tag 把它映射回调用方写的键（`item`）。

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.gin.api.addr=127.0.0.1:8032
spring.gin.api.driver=api
```

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-gin/examples/validation
go run . -manual
```

终端 2，执行验证命令：
```bash
curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":2}' http://127.0.0.1:8032/orders
# -> 200，{"count":2,"item":"book","order_id":"ord-book"}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"count":2}' http://127.0.0.1:8032/orders
# -> 400，{"error":"validation failed","fields":[{"field":"item","rule":"required"}]}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":101}' http://127.0.0.1:8032/orders
# -> 400，fields 里有一条 "count"、规则 "lte"

curl -i http://127.0.0.1:8032/greet
# -> 400，fields 里有一条 "name"
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `gs.RunSmoke` 自断言上面每个功能，
最后打印 `SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 8032 端口不再接受连接。
退出码 0 表示通过。不需要任何外部服务。
