# starter-goframe/http 校验示例

在 goframe 类型化 handler 里做请求校验。规则是请求结构体上的 `v` 标签；ghttp 在调用 handler
之前完成解析与校验，因此非法请求永远到不了业务代码。不需要手写校验逻辑。

[English](README.md) | [中文](README_CN.md)

## 演示什么

**1. 规则写在请求结构体上，紧挨着它约束的字段。**

```go
type greetReq struct {
	Name string `json:"name" v:"required|length:2,16"`
	Age  string `json:"age"  v:"required|integer|between:1,150"`
}
```

类型化 handler（`func(ctx, req *greetReq) (*greetRes, error)`）会让 ghttp 调用
`Request.Parse`：先转换 query/body，再执行 `v` 规则。接收裸 `*ghttp.Request` 的 handler 不会
自动校验。

**2. 违反规则的请求到不了 handler。** 自测统计 handler 调用次数：两次拒绝都没有增加计数。

**3. starter 不塑造响应，应用自己决定。** ghttp 把校验错误记为
`gcode.CodeValidationFailed`（51）。示例自己的 `respond` 中间件把它映射为 HTTP `400` +
`{code,message}`。另一种选择是 `ghttp.MiddlewareHandlerResponse`：它把同一个 code 放进 200
信封返回——这也是本示例改用自己中间件、以便教学上看到 400 的原因。

**4. 当类型规则重要时，字段就声明成字符串。** `Request.Parse` 先转换后校验，而 goframe 的转换
是宽松的：`"abc"` 赋给 `int` 字段会静默变成 `0`，`integer` 规则就看不到原值。把 `Age` 声明为
`string`，`integer` 才能报告真正的问题：

```
The age value `abc` is not an integer
```

handler 直接使用校验过的字符串。边界是闭区间：`150` 会被接受。

## 自测断言

- 合法请求到达 handler，返回 `Hello, Go-Spring (age 10)!`，code 为 `0`；
- 缺少必填字段返回 HTTP `400`、code `51`，消息包含 `name`，且 handler 未被调用；
- `age` 非整数返回 HTTP `400`、code `51`，消息包含 `age`，且 handler 未被调用；
- 上界 `150` 被接受并到达 handler；
- 计数器证明只有两个合法请求调用了 handler；
- `gs.RunSmoke` 返回后监听端口已关闭。

## 目录结构

- `main.go`：挂载路由的单个 `RegisterFunc`、请求/响应类型、响应中间件与自测
- `conf/app.properties`：一个 goframe HTTP 条目；由单个 `RegisterFunc` 服务

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter/starter-goframe/http/example-validation
go run . -manual
```

终端 2：
```bash
curl -i -X POST http://127.0.0.1:8020/greet \
  -H 'Content-Type: application/json' -d '{"name":"Go-Spring","age":"10"}'
# -> 200 {"code":0,"message":"OK","data":{"message":"Hello, Go-Spring (age 10)!"}}

curl -i -X POST http://127.0.0.1:8020/greet \
  -H 'Content-Type: application/json' -d '{"age":"10"}'
# -> 400 {"code":51,"message":"The name field is required"}

curl -i -X POST http://127.0.0.1:8020/greet \
  -H 'Content-Type: application/json' -d '{"name":"Go-Spring","age":"abc"}'
# -> 400 {"code":51,"message":"The age value `abc` is not an integer"}
```

按 Ctrl+C 停止，示例随后检查监听端口已关闭。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待其自测完成，退出码 0 表示通过。不需要外部服务。
