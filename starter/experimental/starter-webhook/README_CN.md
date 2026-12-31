# starter-webhook

[English](README.md) | [中文](README_CN.md)

`starter-webhook` 为 Go-Spring 提供零第三方依赖的通知支持：多实例 webhook
通知器，按接收方自己的载荷格式 POST —— generic JSON、钉钉、飞书、企业微信
或 Slack —— 支持可选的 HMAC 加签、逐次发送的韧性（限流/熔断/故障注入）
与逐次投递的可观测。需要邮件通道时配合 `starter-mail` 使用。

## 安装

```bash
go get go-spring.org/starter-webhook
```

## 快速开始

### 1. 导入

```go
import _ "go-spring.org/starter-webhook"
```

### 2. 配置

前缀即实现名，因此 `spring.webhook` 下每个条目都是一个实例；不存在 `backend`
判别字段。

```properties
# 通用接收端（自建端点）
spring.webhook.ops.url=https://alerts.examples/basic/.com/hook
# 共享 tls 块（默认关闭）；接收方用私有证书时把它的 CA 配进来：
# spring.webhook.ops.tls.enabled=true
# spring.webhook.ops.tls.ca-file=/etc/certs/internal-ca.pem
spring.webhook.ops.channel=generic

# 钉钉群机器人（加签密钥可选）
# spring.webhook.ding.url=https://oapi.dingtalk.com/robot/send?access_token=xxx
# spring.webhook.ding.channel=dingtalk
# spring.webhook.ding.secret=SEC...

# 飞书 / 企业微信 / Slack 机器人
# spring.webhook.feishu.url=https://open.feishu.cn/open-apis/bot/v2/hook/xxx
# spring.webhook.feishu.channel=feishu
# spring.webhook.feishu.secret=...
# spring.webhook.wecom.url=https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=xxx
# spring.webhook.wecom.channel=wecom
# spring.webhook.slack.url=https://hooks.slack.com/services/XXX/YYY/ZZZ
# spring.webhook.slack.channel=slack
```

### 3. 注入

```go
type Service struct {
    Ops  *StarterWebhook.Notifier `autowire:"ops"`
    Ding *StarterWebhook.Notifier `autowire:"ding"`
}
```

### 4. 使用

```go
err := s.Ops.Send(ctx, &StarterWebhook.Notification{
    Title: "deploy",
    Text:  "api 服务已发布",
})
```

`Title` 是标题（多数接收方渲染为加粗/markdown），`Text` 是正文。非 2xx
应答（以及厂商错误体）都会以错误形式返回。

## 核心特性

- **五种通道、一套 API** — `generic`、`dingtalk`、`feishu`、`wecom`、
  `slack`；换接收方是改配置，不是改代码。
- **加签** — `secret` 自动启用钉钉加签（timestamp+sign 查询对）或飞书
  签名。
- **韧性** — 每次 Send 走治理执行器（`webhook:<name>:<channel>`），端点
  抖动会被熔断而不是堆请求。治理未接入（容器里没有 `各策略根` 的 bean）
  时退化为只观测、不受治理的执行器（每客户端告警一次）。
- **可观测** — 每次 Send **声明**自己的语义身份（span `webhook.send`；指标
  前缀 `messaging.client`；有界 label `messaging.system`、`messaging.operation`、
  `webhook.channel`），并路由经过 resilience 执行器；执行器上的 observe 层是唯一
  **发射点**：span、`messaging.client.operation.duration` 与
  `messaging.client.attempt.duration` 直方图，以及每次投递一行访问日志。
  starter 自身不发射任何信号。未引入 `starter-otel` 时 OTel 全局为空操作。
- **天然无状态** — 不持有连接、无健康指示器、无 destroy 钩子；为什么没有
  启动探针见下文《设计说明》。
- **TLS** — 共享 `tls.*` 块（`enabled`、`cert-file`、`key-file`、`ca-file`、
  `server-name`、`insecure-skip-verify`）作用于该 POST；默认关闭，默认 transport
  原样不动。

## 高级特性

**多通知器** — 任意多个端点、混合通道，按 bean 名选择（见上面配置块）。前缀即
实现名，因此每个条目都是一个实例并被直接绑定（`conf.BindEach`）——不存在家族级
默认桶，也没有逐 key 回退。

**扇出助手** — 把同一条通知发往你持有的每个通道；通知器是彼此独立的
bean：

```go
for _, n := range []*StarterWebhook.Notifier{s.Ops, s.Ding} {
    _ = n.Send(ctx, note)
}
```

## 设计说明

* **有意不做启动探针。** 唯一通用的 webhook 探针就是一次真实 POST，而启动期向
  生产聊天群发一条垃圾通知，比首次发送才报错是更糟的失败模式。
* **无探针时的失败时机。** 未知 `channel` 在配置绑定期即失败（不需要网络）；非法的
  `url` 在首次发送时带端点信息浮出。
* **`200` 带错误体是厂商怪癖。** 某些钉钉／飞书配置会用 `200` 应答但正文里带错误；
  非 2xx 一定是错误，而「200 带错误体」只在接收方返回非 200 时才被拦下。需要
  body 级错误解析的通道属于 `buildPayload` 的自定义扩展。
* **遥测不含凭证。** 目标主机作为 `Detail` 进 span 和日志，永不作为指标标签；
  携带 token 的完整 URL 绝不进遥测。
