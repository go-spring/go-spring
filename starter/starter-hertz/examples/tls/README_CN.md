# starter-hertz Example

一个跑在双向 TLS 上的 server。TLS 是纯配置——server 条目下的 `tls` 块——所以 `Driver` 只挂一条普通路由，
完全不含 TLS 代码：`cert-file`/`key-file` 是服务端证书对，`ca-file` 让 server 要求并校验客户端证书。

证书在启动时生成（`certs.go`），所以示例不提交任何私钥，也不会过期。

## 验证

`check.sh` 在进程内运行示例，示例用三个客户端断言 server：带客户端证书的 HTTPS 调用得到 200；不带证书时
server 拒绝握手（`certificate required`）；明文 HTTP 请求得不到任何应答——hertz 的 TLS 监听器直接关闭连接
（curl 报 “Empty reply from server”）——到不了 handler。脚本随后
要求 `SMOKE OK` marker，并确认监听端口已释放。

## 功能

- **配置即 mTLS**：server 条目上的 `spring.hertz.tls.tls.enabled`、`cert-file`、`key-file`、`ca-file`；不用写代码
- **强制客户端证书**：`ca-file` 把 server 从 TLS 切换为 mTLS
- **拒绝明文**：监听器只讲 TLS
- **生成证书**：一个 CA、一张给 `127.0.0.1` 的服务端叶证书、一张客户端叶证书，每次启动写到 `certs/` 下，
  且不进仓库

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.hertz.tls.addr=127.0.0.1:18445
spring.hertz.tls.driver=api
spring.hertz.tls.tls.enabled=true
spring.hertz.tls.tls.cert-file=certs/server.crt
spring.hertz.tls.tls.key-file=certs/server.key
spring.hertz.tls.tls.ca-file=certs/ca.crt
```

路径相对于本示例目录。去掉 `ca-file` 就是单向 TLS：server 出示证书，客户端用自己信任的根证书去校验。

## 手动测试

终端 1，启动服务并保持运行——启动前会先生成 `certs/`：
```bash
cd starter/starter-hertz/examples/tls
go run . -manual
```

终端 2，调用它。信任生成的 CA，并出示客户端证书对：
```bash
curl --cacert certs/ca.crt --cert certs/client.crt --key certs/client.key https://127.0.0.1:18445/ping
# -> pong

# 不带客户端证书，握手被拒。
curl --cacert certs/ca.crt https://127.0.0.1:18445/ping
# -> curl: (56) ... certificate required

# 明文 HTTP 到不了 handler：连接被直接关闭，没有应答（curl 退出码 52）。
curl http://127.0.0.1:18445/ping
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `gs.RunSmoke` 自断言三个客户端场景，最后打印
`SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 18445 端口不再接受连接。退出码 0 表示通过。
不需要任何外部服务。
