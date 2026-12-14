# starter-go-zero/rest 流式示例

[English](README.md) | [中文](README_CN.md)

通过标准 `http.Flusher` 发送三个 server-sent event。流式不需要 starter 特殊
支持：`RegisterFunc` 拥有路由，而 go-zero 的原生超时 handler 会跳过带
`Accept: text/event-stream` 的请求，因此配置的 `Timeout` 不会切断流。

## 讲了什么

**1. 有 `http.Flusher` 就够了。** handler 写 `data: ...` 行并在每行后调用
`Flush`；go-zero 的超时包装会把 `Flush` 转发给底层 writer。

**2. 原生超时 handler 认识 SSE。** `conf/api.yaml` 设了 `Timeout: 2000`，但流
每个连接持续约 200ms 也不会被切断，因为请求带了 SSE accept header。

**3. 自测证明是流式而非缓冲。** 它记录三个事件的到达时间，要求首尾至少间隔
150ms；如果响应被缓冲，三个事件会同时到达。

## 冒烟测试

```bash
./check.sh
```

示例自断言顺序与到达间隔并打印 `SMOKE OK`，无需外部服务。
