# starter-goframe/http Validation

[English](README.md) | [中文](README_CN.md)

校验属于 goframe：类型化处理器的请求带 `v` 标签，ghttp 在调用业务函数之前完成
解析与校验。starter 不做任何校验。

## 展示内容

**1. `v` 标签驱动校验。** `Name` 必填且有长度范围；`Age` 是 1 到 150 的整数
（用字符串承载，便于 `integer` 规则拒绝非数字输入）。

**2. 失败发生在处理器之前。** 处理器调用计数器在两次非法请求后仍为 1，证明它们
都没有进入业务代码。

**3. 错误映射由应用决定。** 一个小的响应中间件把 goframe 的校验错误转成 400 JSON
包裹。starter 不规定响应形状。

## 配置

```properties
spring.http.server.enabled=false
spring.goframe-http.api.addr=127.0.0.1:18083
spring.goframe-http.api.driver=api
spring.goframe-http.api.name=goframe-http-validation
```

## 手动测试

终端 1：

```bash
go run . -manual
```

终端 2：

```bash
curl -s -X POST http://127.0.0.1:18083/greet \
  -H 'Content-Type: application/json' \
  -d '{"name":"Go-Spring","age":"10"}'
curl -i -X POST http://127.0.0.1:18083/greet \
  -H 'Content-Type: application/json' -d '{"age":"10"}'
curl -i -X POST http://127.0.0.1:18083/greet \
  -H 'Content-Type: application/json' -d '{"name":"Go-Spring","age":"abc"}'
```

## 冒烟测试

```bash
./check.sh
```

示例自断言合法、缺字段、错误类型三类请求以及处理器计数器，打印 `SMOKE OK`；
脚本检查该标记以及 SIGTERM 优雅停机。无需外部服务。
