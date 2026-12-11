# starter-goframe/http TLS 示例

一个只提供 TLS 的 goframe HTTP 实例。证书对在启动时生成，因此示例不提交私钥、也不会过期。
Go-Spring 只提供生命周期；TLS 是 `Driver` 里的 goframe 原生配置。

[English](README.md) | [中文](README_CN.md)

## 演示什么

**1. TLS 没有 starter 配置键。** 条目仍然只有 `driver`、`addr`、`name`；地址的含义由 `Driver`
决定。TLS 监听就是普通的 `ghttp.Server` 配置。

**2. 三个调用的作用。**

```go
svr.SetHTTPSAddr(c.Addr)                              // HTTPS 监听地址
svr.SetAddr("")                                       // 不再开明文监听
svr.EnableHTTPS("certs/server.crt", "certs/server.key") // 加载证书对
svr.SetTLSConfig(&tls.Config{MinVersion: tls.VersionTLS12}) // 握手策略
```

- `EnableHTTPS` 没有返回值。文件不存在时它调用 `Fatalf` 直接退出进程，所以 `main` 必须在容器
  启动之前把证书写好。
- `SetTLSConfig` 定制握手，同时保留 `EnableHTTPS` 加载的证书对。
- ghttp 默认会在 `:0` 上开一个明文监听。`SetAddr("")` 去掉它，配置的地址因此只提供 TLS。

**3. ghttp 也可以同时提供两者。** 同时设置 `Address` 与 `HTTPSAddr` 时，ghttp 会监听两个：`addr`
上明文、`https-addr` 上 TLS。还有另一种简写：只调用 `SetTLSConfig`（不设 `HTTPSAddr`）时，
ghttp 会把 `Address` 提升为 HTTPS 地址并清空明文地址。示例选择显式写法，不依赖该提升。

**4. 证书是生成而非提交的。** `certs.go` 生成一个 CA、一对覆盖 `127.0.0.1` 与 `localhost` 的
服务端证书，以及第二个不签任何服务端证书的 CA。`certs/` 已 gitignore。

## 自测断言

- 信任示例 CA 的客户端发 HTTPS 请求成功，返回 `Hello over TLS!`；
- 对同一端口发明文 HTTP 请求会被拒绝（`400 Client sent an HTTP request to an HTTPS server`，或
  握手错误），且永远不会到达 handler；
- 信任无关 CA 的客户端在握手阶段证书校验失败（`x509: certificate signed by unknown authority`）；
- 两次拒绝之后，可信客户端仍能正常请求；
- `gs.RunSmoke` 返回后监听端口已关闭。

## 目录结构

- `certs.go`：CA、服务端证书对与 rogue CA
- `main.go`：TLS `Driver`、handler 与自测
- `conf/app.properties`：一个命名 TLS `Driver` 的 goframe HTTP 条目

## 手动验证

终端 1，启动服务并保持运行：
```bash
cd starter/starter-goframe/http/example-tls
go run . -manual
```

终端 2：
```bash
curl --cacert certs/ca.crt https://127.0.0.1:8443/hello
# -> Hello over TLS!

curl http://127.0.0.1:8443/hello
# -> 400 Client sent an HTTP request to an HTTPS server.
```

按 Ctrl+C 停止，示例随后检查监听端口已关闭。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待其自测完成，退出码 0 表示通过。不需要外部服务。
