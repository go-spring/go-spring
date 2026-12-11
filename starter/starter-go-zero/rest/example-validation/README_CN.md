# starter-go-zero/rest 校验示例

[English](README.md) | [中文](README_CN.md)

go-zero REST handler 里的请求校验。`httpx.Parse` 从查询串填充请求结构体，然后调用结构体的
`Validate` 方法；因此缺字段、类型错误或违反业务规则的请求在 handler 运行之前就被拒绝。starter
不参与塑形：示例自己的错误渲染器把失败变成 400 JSON 响应。

## 它讲了什么

**1. 解析和校验是同一次调用的两个阶段。** form tag 声明哪些字段必填以及它们的 Go 类型；
`httpx.Parse` 在填充结构体的同时执行这两项检查：

```go
type greetReq struct {
	Name string `form:"name"`
	Age  int    `form:"age"`
}
```

不带 `optional` 的字段是必填（`field "name" is not set`），字段类型决定转换方式
（`age=abc` 会以 `strconv.ParseInt` 错误失败）。这两种错误都属于解析错误。

**2. 语义规则放在 `Validate` 里。** 解析完成后，`httpx.Parse` 检查请求是否实现了
`validation.Validator`（`Validate() error`），是则调用。范围规则应该放在这里，因为此时值已经
存在且类型正确：

```go
func (r greetReq) Validate() error {
	if r.Age < 0 || r.Age > 150 {
		return fmt.Errorf("age must be between 0 and 150, got %d", r.Age)
	}
	return nil
}
```

go-zero 没有结构体 tag 级别的校验 DSL（区别于 goframe 或 validator/v10）。另一个选择是
`httpx.SetValidator`：为没有实现 `Validate` 的结构体安装一个进程级校验器；按结构体写方法能把
规则放在字段旁边。

**3. 被拒绝的请求不会进入 handler。** 示例统计 handler 调用次数。缺字段、类型错误、越界三类
请求都不会增加计数，因此断言不只是“返回了 400”，而是“业务代码没有运行”。

**4. 响应形状归应用。** handler 把解析和校验错误包进本地 `requestError`，交给
`httpx.ErrorCtx`；进程级的 `httpx.SetErrorHandler` 把它渲染成 `{"code":400,"message":...}`，
意外错误渲染成 500。starter 只绑定 `driver`、`addr`、`name`，这些都与它无关。

**5. 边界值是闭区间。** `0` 和 `150` 被接受，`151` 被拒绝。

## 路由

| 路由 | 结果 |
| --- | --- |
| `GET /greet?name=Go-Spring&age=10` | `200 {"message":"Hello, Go-Spring (age 10)!"}` |
| `GET /greet?age=10` | `400 {"code":400,"message":"field \"name\" is not set"}` |
| `GET /greet?name=Go-Spring&age=abc` | `400`，消息报告 `strconv.ParseInt` 失败 |
| `GET /greet?name=Go-Spring&age=151` | `400 {"code":400,"message":"age must be between 0 and 150, got 151"}` |
| `GET /greet?name=Boundary&age=0` / `...&age=150` | `200`，两个边界都接受 |

## 自断言覆盖什么

- 合法请求进入 handler、返回问候语，计数器变为 1；
- 缺少必填 `name` 返回 `400`，消息点出 `name`，计数器保持 1；
- `age` 非整数返回 `400`，消息包含非法值，计数器保持 1；
- `age=151` 返回 `400` 和范围消息，计数器保持 1；
- 边界值 `0` 和 `150` 被接受，计数器升到 3；
- `gs.RunSmoke` 返回后监听器已关闭。

## 布局

- `main.go`：`Driver`、请求结构体、`Validate`、路由与自断言
- `conf/app.properties`：一个 go-zero REST 条目，点名校验 `Driver`

## 手动测试

终端 1，启动服务并保持运行：

```bash
cd starter/starter-go-zero/rest/example-validation
go run . -manual
```

终端 2：

```bash
curl -i 'http://127.0.0.1:8888/greet?name=Go-Spring&age=10'
# -> 200 {"message":"Hello, Go-Spring (age 10)!"}

curl -i 'http://127.0.0.1:8888/greet?age=10'
# -> 400 {"code":400,"message":"field \"name\" is not set"}

curl -i 'http://127.0.0.1:8888/greet?name=Go-Spring&age=abc'
# -> 400 {"code":400,"message":"strconv.ParseInt: parsing \"abc\": invalid syntax"}

curl -i 'http://127.0.0.1:8888/greet?name=Go-Spring&age=151'
# -> 400 {"code":400,"message":"age must be between 0 and 150, got 151"}
```

按 `Ctrl+C` 停止；示例随后检查监听器已关闭。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例：示例对真实服务器发送上述请求，并断言状态码与 handler 计数。退出码 0 表示
通过；不需要任何外部服务。
