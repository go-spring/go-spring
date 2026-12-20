# starter-trpc TLS 示例

一个 tRPC 服务跑在 TLS 上，同时校验客户端 —— 即双向 TLS（mTLS）。证书在启动时生成，
示例不提交任何私钥，也不会过期。TLS 相关配置全部在 `trpc_go.yaml` 里；Go-Spring 只提供生命周期。

[English](README.md) | [中文](README_CN.md)

## 它讲了什么

**1. TLS 是 service entry 的键，不是 starter 的键。** 服务端条目声明自己的证书对，
以及给客户端证书签名的 CA：

```yaml
server:
  service:
    - name: trpc.helloworld.greet.GreetService
      ip: 127.0.0.1
      port: 8010
      tls_cert: certs/server.crt
      tls_key: certs/server.key
      ca_cert: certs/ca.crt      # 要求并校验客户端证书
```

**2. 两侧的 `ca_cert` 含义不同。**

| 侧 | 字段 | 含义 |
| --- | --- | --- |
| server | `ca_cert` | 给**客户端**证书签名的 CA；设置即开启 mTLS |
| client | `ca_cert` | 给**服务端**证书签名的 CA |
| client | `tls_cert` / `tls_key` | 客户端自己的证书对，服务端索要时出示 |
| client | `tls_server_name` | 与服务端证书 SAN 比对的名字 |

**3. 单向 TLS 就是去掉一个字段**：去掉服务端的 `ca_cert`，服务端不再索要客户端证书；
去掉客户端的证书对，客户端不再出示。

**4. 反例必须新建连接。** tRPC 按 target 复用连接，第二次调用若沿用上一条 mTLS 连接，
即使换了 TLS 选项也会成功。示例给反例加上 `client.WithDisableConnectionPool()`，
强制每次重新握手。

**5. 证书是生成出来的，不是提交的。** `smoke/certs` 生成 CA、`localhost` / `127.0.0.1` 的服务端
证书对和客户端证书对，在 `trpc_go.yaml` 加载前写入 `certs/`（已 gitignore）。示例里没有任何固定密钥。

## 自测断言了什么

- 生成的 proxy 不带任何 option 即可调用成功，走的是文件里的地址、证书对与 CA（mTLS）；
- 不出示客户端证书的调用在握手中被拒绝；
- 用错误的服务端名字校验证书的调用被拒绝；
- 两次拒绝之后服务端仍能正常提供 mTLS 调用。

## 目录

- `idl/greet.proto`：服务定义
- `smoke/certs`（共享包）：CA 与两套叶子证书
- `main.go`：实现与自测
- `trpc_go.yaml`：带 TLS 字段的服务端、客户端条目

## 手动测试

终端 1 启动服务并保持运行：
```bash
cd starter/starter-trpc/examples/tls
go run . -manual
```

然后用配置了 TLS 的 tRPC 客户端调用 `127.0.0.1:8010` 上的
`trpc.helloworld.greet.GreetService/Greet`；`certs/` 里有 CA、服务端证书对和客户端证书对可以直接指向。

验证完毕后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待自测完成；退出码 0 表示通过。不需要任何外部服务。
