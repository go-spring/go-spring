# starter-echo Example

[English](README.md) | [中文](README_CN.md)

一个实例，处理器用 echo 自己的机制绑定并校验请求。**starter 不做任何校验**：绑定（带 `json` / `query`
tag 的 `c.Bind`）是框架的，校验器也是——echo 一个都不带，所以由应用在 `Driver` 里、在路由旁边，
把校验器装到引擎上。校验失败时返回指名字段的 400 JSON。

## 验证

`check.sh` 在进程内运行示例，示例从外部断言每一种情况：合法的订单通过；缺 `item` 和越界的 `count`
各自被拒并指名字段；非法 JSON 在校验之前就被拒；查询路由拒绝缺 `name` 的请求。`check.sh` 要求
`SMOKE OK` marker，最后确认监听端口已释放。

## 功能

- **JSON body 绑定**：`POST /orders` 用 `c.Bind` 绑定 `{item, count}`，再按 `validate` tag 校验
  （`required,min=1,max=32`、`required,gt=0,lte=100`）
- **查询参数绑定**：`GET /greet?name=` 通过 `query` tag 绑定——echo 只为显式 tag 绑定查询参数——且
  `name` 必填
- **字段级 400**：`{"error":"validation failed","fields":[{"field":"item","rule":"required"}]}`
- **校验器是应用的**：在装上 `echo.Validator` 之前，echo 的 `c.Validate` 返回
  `ErrValidatorNotRegistered`；本示例把 `go-playground/validator` 适配上去
- **一个错误处理器**：`e.HTTPErrorHandler` 决定所有 4xx 和 5xx 的形状

## 按框架的错误类型分支

`c.Validate` 返回装上的校验器的结果；对 go-playground 来说，规则失败时就是
`validator.ValidationErrors`，处理器不去解析错误消息字符串：

```go
var verrs validator.ValidationErrors
if !errors.As(err, &verrs) {
	return err // 不是校验结论
}
for _, fe := range verrs {
	fields = append(fields, fieldError{Field: names[fe.Field()], Rule: fe.Tag()})
}
```

`fe.Field()` 是 Go 字段名（`Item`）；`wireNames` 按 struct tag 把它映射回调用方写的键（`item`）。
无法绑定的 body 由 `c.Bind` 以 `*echo.HTTPError` 报出，应答为 `{"error":"malformed request"}`，
与校验失败区分开。

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.echo.api.addr=127.0.0.1:8041
spring.echo.api.driver=api
```

没有校验配置键：tag 是代码，校验器由 `Driver` bean 接线。

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-echo/examples/validation
go run . -manual
```

终端 2，执行验证命令：
```bash
curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":2}' http://127.0.0.1:8041/orders
# -> 200，{"count":2,"item":"book","order_id":"ord-book"}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"count":2}' http://127.0.0.1:8041/orders
# -> 400，{"error":"validation failed","fields":[{"field":"item","rule":"required"}]}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":101}' http://127.0.0.1:8041/orders
# -> 400，fields 里一条 "count"，rule 为 "lte"

curl -i 'http://127.0.0.1:8041/greet'
# -> 400，fields 里一条 "name"
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `gs.RunSmoke` 自断言上面每个功能，
最后打印 `SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 8041 端口不再接受连接。
退出码 0 表示通过。不需要任何外部服务。
