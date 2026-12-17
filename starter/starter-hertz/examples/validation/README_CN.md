# starter-hertz Example

单实例，handler 用 hertz 自己的机制绑定并校验请求。**starter 不做任何校验**：绑定（hertz 的 binder 和
`json`/`query` tag）与规则（`vd` tag 里的 go-tagexpr 表达式）都是框架的，写在 `Driver` 里。
校验失败时返回 400 JSON，并指名出错的字段。

## 验证

`check.sh` 在进程内运行示例，示例从外部断言每种情况：合法订单通过；缺 `item`、`count` 越界各自被拒
且指名字段；格式错误的 JSON 作为解码错误被拒；查询路由拒绝缺失的 `name`。`check.sh` 要求
`SMOKE OK` marker，最后确认监听端口已释放。

## 功能

- **body 绑定 + 校验**：`POST /orders` 接收 `{"item","count"}`；规则
  （`len($) > 0 && len($) <= 32`、`$ > 0 && $ <= 100`）写在 `vd` tag 上
- **query 绑定 + 校验**：`GET /greet?name=` 必须带 `name`
- **字段级 400 响应**：`{"error":"validation failed","fields":[{"field":"item","rule":"required, at most 32 characters"}]}`
- **区分解码错误**：格式错误的 JSON 同样是 400，但报的是 `{"error":"invalid request",...}`，
  而不是字段失败

## 按框架的错误类型分支

hertz 的校验器用一个定义在 internal 包里的错误类型报告失败的表达式，没法直接用 `errors.As` 去匹配。
不过它的错误工厂是公开的：binder 用一个返回示例自己的 `ruleFailure` 的工厂构造，handler 按这个类型
分支，不去解析消息字符串。Bind 和 Validate 是两次调用，解码错误和规则失败就是这样区分开的：

```go
if err := binder.Bind(&c.Request, &req, c.Params); err != nil {
	invalidRequest(c, err) // body 解不出来：没有字段可指名
	return
}
if err := binder.Validate(&c.Request, &req); err != nil {
	var failure *ruleFailure
	if !errors.As(err, &failure) {
		invalidRequest(c, err)
		return
	}
	c.JSON(http.StatusBadRequest, utils.H{"error": "validation failed",
		"fields": []fieldError{{Field: wireName(req, failure.path), Rule: failure.rule}}})
	return
}
```

校验器报告的是 Go 字段名（`Item`）；`wireName` 按结构体 tag 把它映射回调用方写的键（`item`）。
`rule` 是 `vd` tag 里用 `msg:'...'` 声明的消息。

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.hertz.api.addr=127.0.0.1:8054
spring.hertz.api.driver=api
```

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-hertz/examples/validation
go run . -manual
```

终端 2，执行验证命令：
```bash
curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":2}' http://127.0.0.1:8054/orders
# -> 200，{"count":2,"item":"book","order_id":"ord-book"}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"count":2}' http://127.0.0.1:8054/orders
# -> 400，{"error":"validation failed","fields":[{"field":"item","rule":"required, at most 32 characters"}]}

curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"item":"book","count":101}' http://127.0.0.1:8054/orders
# -> 400，fields 里有一条 "count"、规则 "must be 1..100"

curl -i http://127.0.0.1:8054/greet
# -> 400，fields 里有一条 "name"
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `gs.RunSmoke` 自断言上面每个功能，
最后打印 `SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 8054 端口不再接受连接。
退出码 0 表示通过。不需要任何外部服务。
