# starter-luohua 基础示例

[English](README.md) | [中文](README_CN.md)

一个最小服务，空导入 starter-luohua。luohua 提供 SSO 校验器、错误目录，以及把业务 header 传播成 span 属性的传播器（不注入日志字段）；应用像用任何 starter 一样，在它上面接自己的路由。

## 讲了什么

- **luohua 的 bean 靠注入拿到。** `Controller` 收一个 `security.TokenValidator`、
  `*LuohuaSSO` 和 `i18n.MessageSource`，容器从 `spring.luohua.identity` 和
  `spring.luohua.i18n` 把它们装配进来。
- **`GET /token` 是开放的。** 它给演示用户签发一个带 `orders:read` 的 luohua 令牌。
- **`GET /api/orders` 受保护**，用的是示例自己的 gin 适配器
  （[security_gin.go](security_gin.go)），底下是 luohua 的校验器：没有令牌 401，
  令牌权限不足 403，合法令牌返回主体和一条目录里的消息。

## 配置

`conf/app.properties`：

```properties
spring.gin.api.addr=127.0.0.1:18080
spring.luohua.identity.secret=example-secret
spring.luohua.identity.issuer=luohua
spring.luohua.i18n.default-locale=zh
```

## 手动验证

终端 1，启动服务并保持运行：

```bash
cd starter/starter-luohua/examples/basic
go run . -manual
```

终端 2：

```bash
curl -s http://127.0.0.1:18080/token                        # {"token":"..."}

curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:18080/api/orders   # 401

TOKEN=$(curl -s http://127.0.0.1:18080/token | sed -E 's/.*"token":"([^"]+)".*/\1/')
curl -s -H "Authorization: Bearer ${TOKEN}" http://127.0.0.1:18080/api/orders
```

最后一条返回主体和中文目录消息。在终端 1 按 `Ctrl+C` 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 先跑示例的单测，再构建并运行示例；示例通过 HTTP 走一遍自己的路由，
打印 `SMOKE OK`，失败时非零退出。脚本随后断言端口已释放。不需要任何外部服务。
