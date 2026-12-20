# starter-trpc 重试与对冲示例

tRPC-Go 的两种请求重发策略，都来自 `slime` 插件、都在 `trpc_go.yaml` 里配置：**重试（retry）**
等失败后再发；**对冲（hedging）** 在第一次请求慢时立刻再发一次。策略按 callee 方法选择，
所以 `greet.proto` 里两个 RPC 各用一种。

[English](README.md) | [中文](README_CN.md)

## 它讲了什么

**1. 重试按错误码选择。** `retry1` 把 `31`（`RetServerSystemErr`）列为可重试错误，
于是 `Greet` 前两次返回 31，客户端第三次尝试成功 —— 应用只看得到成功：

```yaml
retry1: &retry1
  max_attempts: 3
  backoff:
    linear: [10ms, 50ms]
  retryable_error_codes: [31]
```

省略 `retryable_error_codes` 时，默认重试四个框架错误码：21、111、131、141。

**2. 对冲不等失败。** `hedging1` 在 `hedging_delay` 之后、第一次请求还在途中时就发起第二次；
第一个成功的响应胜出，其余被取消。它解决的是长尾延迟，不是错误：

```yaml
hedging1: &hedging1
  max_attempts: 3
  hedging_delay: 30ms
  non_fatal_error_codes: [31]
```

`Hedge` 每次尝试睡 150ms，所以 30ms 的延迟下，一次调用会有三次尝试到达服务端，
而调用方仍然只等第一次的响应。

**3. 同一策略里重试与对冲互斥。** `retry_hedging` 下只能配 `retry` 或 `hedging` 之一；
两个都配时 slime 用对冲。`retry_hedging: {}` 表示该方法的策略被禁用。

**4. filter 与 plugin 必须成对。** 匿名导入 `trpc-filter/slime`，在 `client.filter` 里写
`slime`，并把配置放在 `plugins.slime.default`。同一份 `client` 块被读两次：框架取地址与超时，
slime 取策略。

**5. 与其他 filter 的顺序很重要。** 放在 `slime` 之前的 filter 只看到一次调用；
放在之后的 filter 会看到每一次尝试。示例没有别的客户端 filter，但加指标或链路时要考虑这一点。

## 自测断言了什么

- `Greet("flaky")` 成功，且服务端恰好看到 **3** 次尝试；
- `Hedge` 返回时服务端已看到 **至少 2** 次尝试，耗时约为一次尝试而不是累加。

注意重试只能用于幂等调用 —— 示例里的 `Greet` 是读操作。

## 目录

- `idl/greet.proto`：两个 RPC，各对应一种策略
- `main.go`：实现与自测
- `trpc_go.yaml`：两个策略、客户端块与 slime 插件配置

## 手动测试

终端 1 启动服务并保持运行：
```bash
cd starter/starter-trpc/examples/retry
go run . -manual
```

调用 `127.0.0.1:8012` 上的 `trpc.helloworld.greet.GreetService/Greet`：`name` 为 `flaky`
时 `Greet` 需要三次尝试，`Hedge` 在第一次慢响应后返回。

验证完毕后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 运行示例并等待自测完成；退出码 0 表示通过。不需要任何外部服务。
