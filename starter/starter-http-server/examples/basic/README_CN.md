# starter-http-server Example

[English](README.md) | [中文](README_CN.md)

一个配置实例、一个 `Server` bean、三条挂在 starter 中间件套件后面的路由。监听由 starter 拥有；bean 用
`NewInstance` 构建 server，再在拿到的 mux 上注册路由。这里用一个静态的 token 校验器代替身份提供方，
所以不涉及任何外部服务。

## 验证

`check.sh` 在进程内运行示例：一个由 `spring.http.api` 构建的 server bean（`api`），以及把
`/api/me`、`/api/admin` 和 `/session` 注册到 `Instance.ServeMux` 上的 `Server` bean。示例对每一道
关卡都自校验：`/api/me` 拒绝缺 token 和非法 token，合法 token 通过认证；`admin` 权限守卫
`/api/admin`；`/session` 在 GET 时下发 CSRF cookie，接受把 cookie 里的 token 回显到 header 的 POST，
拒绝不带 token 的 POST。

## 功能

- **单实例**：`spring.http.api` 在 :9090，一个以条目命名的 `gs.Server` bean
- **`Server`**：bean 调 `NewInstance`，在 `Instance.ServeMux` 上注册路由，每条用 `Chain` 包起来
- **bean 与条目同名**：`spring.http.api` 由名为 `api` 的 `Server` bean 装配；条目没有自己的 bean 就构造失败
- **中间件套件**：bearer 路由上是 `Authenticate` 与 `Authorize`，浏览器路由上是 `CSRF`

## 配置

`conf/app.properties`：

```properties
spring.http.api.addr=127.0.0.1:9090
```

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-http-server/examples/basic
go run . -manual
```

终端 2，执行验证命令：
```bash
curl -i http://127.0.0.1:9090/api/me
# -> 401，没有 token

curl -H "Authorization: Bearer good-token" http://127.0.0.1:9090/api/me
# -> hello alice

curl -H "Authorization: Bearer good-token" http://127.0.0.1:9090/api/admin
# -> admin ok
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `smoke.Main` 对每一道关卡自校验，
最后记录 `smoke ok: all security gates verified`。退出码 0 表示通过。不需要任何外部服务。

## 接下来看什么

- [`../`](../)——starter 的 README，有完整的中间件表，以及 `ServerPolicy` 产出的可观测信号
