# starter-goframe/http TLS 示例

一个只提供 TLS 的 goframe HTTP 实例。证书对在启动时生成，因此示例不提交私钥、也不会过期。
Go-Spring 只提供生命周期与配置的地址；TLS 是在 `RegisterFunc` 里开启的 goframe 原生配置。

[English](README.md) | [中文](README_CN.md)

## 演示什么

**1. TLS 没有 starter 配置键。** 条目仍然只有 `addr` 与 `name`；地址的含义由 `RegisterFunc`
决定。TLS 监听就是普通的 `ghttp.Server` 配置。

**2. 一次调用开启 HTTPS，ghttp 会移动地址。**

```go
s.HTTP().EnableHTTPS("certs/server.crt", "certs/server.key",
	&tls.Config{MinVersion: tls.VersionTLS12})
```

- `EnableHTTPS` 没有返回值。文件不存在时它调用 `Fatalf` 直接退出进程，所以 `main` 必须在容器
  启动之前把证书写好。
- starter 已经设置好条目的 `addr`。开启 HTTPS 后，ghttp 在 `Start` 时把该地址移到 HTTPS 监听，
  并去掉明文监听，因此配置的端口只提供 TLS。不需要再单独调用 `SetHTTPSAddr` / `SetAddr("")`。
- 第三个参数是握手策略，同时保留 `EnableHTTPS` 加载的证书对。

**3. ghttp 也可以同时提供两者。** 同时设置 `Address` 与 `HTTPSAddr` 时，ghttp 会监听两个：
`addr` 上明文、`https-addr` 上 TLS。本示例刻意只提供 TLS。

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
- `main.go`：开启 HTTPS 的 `RegisterFunc`、handler 与自测
- `conf/app.properties`：一个 goframe HTTP 条目；`RegisterFunc` 把它变成 TLS 监听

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
