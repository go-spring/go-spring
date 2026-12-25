# starter-kitex 重试示例

Kitex 的客户端失败重试：策略用 `kitex` core 包构建，通过 `callopt.WithRetryPolicy` 按调用传入。
服务端与 starter 都不参与：重试是客户端的决定。不用注册中心、不需要 docker，客户端直接连 `host:port`。

[English](README.md) | [中文](README_CN.md)

## 它讲了什么

**1. 重试按调用显式开启。** Kitex 默认不会重试任意失败。策略构建一次，交给这次调用：

```go
fp := retry.NewFailurePolicy()
fp.WithMaxRetryTimes(2)        // 首次调用之后最多重试两次
fp.WithFixedBackOff(5)         // 两次尝试之间固定毫秒数
fp.WithSpecifiedResultRetry(rr)
p := retry.BuildFailurePolicy(fp)

cli.Echo(ctx, req, callopt.WithRetryPolicy(p))
```

**2. 谓词看到的是 RPC error，不是业务状态码。** 用 `kerrors.NewBizStatusError` 设置的状态码挂在
RPCInfo 的 `BizStatusErr` 上，要等重试循环结束才成为调用结果，所以重试谓词匹配不到它的 code。
应当匹配错误种类。示例匹配 `kerrors.ErrRemoteOrNetwork`；生产里应收窄到你的服务认为可瞬态重试的种类：

```go
rr := &retry.ShouldResultRetry{
    ErrorRetryWithCtx: func(ctx context.Context, err error, ri rpcinfo.RPCInfo) bool {
        return errors.Is(err, kerrors.ErrRemoteOrNetwork)
    },
}
```

Kitex 默认重试超时；非 nil 的 `ShouldResultRetry` 在其之上追加这一类错误。

**3. 重试只用于幂等调用。** 这里的 handler 是读操作。写操作除非可以安全重复，否则不要开启重试；
Kitex 无法替你判断。

**4. 错误要靠线协议带回来。** 两端都安装 TTHeader meta handler，handler 的错误才会以远程错误的形式
到达客户端，供谓词判断。

**5. 同一策略也可以配在客户端。** `client.WithRetryMethodPolicies` 接收按方法名的 map，
`client.WithFailureRetry` 接收通配策略；二者都是这里按调用传入的客户端级等价物。

## 自测断言了什么

- `Echo("flaky")` 成功，且服务端恰好看到 **3** 次尝试（前两次失败）；
- 同一调用**不带**策略时返回服务端错误，且服务端恰好看到 **1** 次尝试。

## 目录

- `idl/echo.thrift`：服务定义
- `kitex_gen/`：生成的桩代码
- `main.go`：handler、重试策略、`Server` bean 与自测
- `conf/app.properties`：server 的 addr 与 name

## 手动测试

终端 1 启动服务并保持运行：

```bash
cd starter/starter-kitex/examples/retry
go run . -manual
```

服务监听 `127.0.0.1:8890`。带重试策略时，`flaky` 消息的 `Echo` 需要三次尝试；不带策略时第一次即失败。

验证完毕后按 `Ctrl+C` 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 构建并运行示例；示例自断言带策略的重试调用与不带策略的调用，失败时非零退出。
不需要任何外部服务。
