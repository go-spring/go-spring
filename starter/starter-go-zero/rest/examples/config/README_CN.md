# starter-go-zero/rest 配置示例

[English](README.md) | [中文](README_CN.md)

展示 starter 的唯一配置路径与唯一原生代码钩子：

- `conf/api.yaml` 是 go-zero 自己的 `RestConf`，由 `conf.Load` 加载。超时、
  `MaxBytes`、中间件开关等原生字段都用 go-zero 的 key 配置，不再镜像一套
  Go-Spring key。
- `Driver` 不是第二条配置路径。它返回 `rest.RunOption`，承载 go-zero 用
  代码表达的部分，这里是一个自定义 404 handler。

## 讲了什么

**1. 原生 RestConf 字段就是配置。** `MaxBytes: 64` 由 go-zero 的 MaxBytes
中间件在 handler 前执行；示例发送 100 字节并期望 `413`。

**2. RunOption 是代码。** 自定义 404 没有配置文件形态，因此由 `Driver`
bean 提供：

```go
gs.Provide(func() StarterGoZeroREST.Driver { return apiDriver{} }).Name("api")

// options is the native option list the server is built with.
func (apiDriver) options(c StarterGoZeroREST.Config) ([]rest.RunOption, error) {
	return []rest.RunOption{rest.WithNotFoundHandler(myNotFound)}, nil
}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterGoZeroREST.Config) (*StarterGoZeroREST.Server, error) {
	opts, _ := apiDriver{}.options(c)
	srv, err := StarterGoZeroREST.NewServer(c, nil, opts...) // the file's settings, then these
	if err != nil {
		return nil, err
	}
	routes(srv.REST())
	return srv, nil
}
```

**3. endpoint 仍归 Go-Spring。** `addr` 覆盖文件里的 Host/Port，其余都是原生
配置。

## 路由

| 路由 | 结果 |
| --- | --- |
| `GET /ok` | `200 {"message":"ok"}` |
| `GET /missing` | `404 custom not found`，来自 `Driver` |
| `POST /echo` 100 字节 | `413`，来自原生 `MaxBytes` |
| `POST /echo` 发送 `hello` | `200 {"bytes":5}` |

## 冒烟测试

```bash
./check.sh
```

示例自断言上表每一行并打印 `SMOKE OK`，无需外部服务。
