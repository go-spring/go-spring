# starter-mail 使用说明 — 参考手册

深度使用文档。概览见 [README.md](README.md)。所有行为声明均对照源码
（`starter.go`、`config.go`、`client.go`）与可运行的 [examples/basic/wiring_test.go/](examples/basic/wiring_test.go/) /
[example-otel/](example-otel/) 核实。**SMTP 与消息语义（header、MIME、附件、认证机制）
见 [go-mail 官方文档](https://github.com/wneessen/go-mail) 与
[RFC 5321](https://www.rfc-editor.org/rfc/rfc5321)** —— 本文只写 go-spring 的增量：
配置、装配、可选启动探测、操作声明。

**激活条件**：前缀即实现名，因此每个 `spring.mail.<name>` 条目都是一个实例，
按名字各创建一个 `*Mailer` bean（`conf.BindEach`）；不存在 `backend` 判别字段。
没有条目则不装配、不做启动拨号，starter
完全惰性。没有 `enabled` key，
也没有默认单例。

---

## 1. 完整工程示例

一个通过命名 mailer 发送 HTML+附件邮件、并经 starter-otel 上报 trace 的通知服务。
文件树（对应 [example-otel/](example-otel/)，已用 docker-compose 的 MailHog + Jaeger
冒烟验证）：

```
demo/
├── go.mod
├── main.go
├── notify.go
└── conf/
    └── app.properties
```

**go.mod**（关键依赖）：

```
require (
    github.com/wneessen/go-mail     latest   # 传递依赖，由 starter 引入
    go-spring.org/spring            v1.3.x
    go-spring.org/starter-mail      latest
    go-spring.org/starter-otel      latest   # 可选：真实 span 导出
)
```

**main.go**：

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-otel"
)

func main() { gs.Run() }
```

**notify.go** —— 应用的全部邮件面：

```go
package notify

import (
    "context"

    "go-spring.org/spring/gs"

    "go-spring.org/starter-mail"
)

// Service 注入一个命名 mailer。第二个 mailer（如营销通道）只是配置变更
// 加一个 autowire 字段——不需要改 starter 代码。
type Service struct {
    Notify *StarterMail.Mailer `autowire:"notify"`
}

func init() {
    gs.Provide(&Service{}).As[gs.Rooter]()
}

// SendReport 自行渲染正文（starter 刻意不带模板引擎），发送一封
// multipart/alternative 邮件并带附件。
func (s *Service) SendReport(ctx context.Context) error {
    return s.Notify.Send(ctx, &StarterMail.Message{
        To:      []string{"alice@examples/basic/wiring_test.go.com"},
        Subject: "daily report",
        Text:    "plain fallback",
        HTML:    "<h1>report</h1>",
        Attachments: []StarterMail.Attachment{
            {Filename: "report.csv", Data: reportBytes()},
        },
    })
}
```

**conf/app.properties** —— 完整注释配置：

```properties
# --- mailer "notify"（每个 spring.mail.<name> 子树一个实例）-------------------
# 前缀即实现名；每个条目都是一个实例。
spring.mail.notify.host=smtp.examples/basic/wiring_test.go.com
spring.mail.notify.port=587
spring.mail.notify.username=apikey
spring.mail.notify.password=${SMTP_PASSWORD}
spring.mail.notify.auth-type=auto
spring.mail.notify.from=noreply@examples/basic/wiring_test.go.com
spring.mail.notify.timeout=10s
spring.mail.notify.tls.mode=starttls
# spring.mail.notify.tls.insecure-skip-verify=false   # 仅测试

# --- 可观测（starter-otel），已在 example-otel 验证 ---------------------------
spring.observability.enable=true
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.trace.insecure=true
spring.observability.trace.sampler-ratio=1.0
```

本地验证时把 mailer 段换成 [examples/basic/wiring_test.go/conf/app.properties](examples/basic/wiring_test.go/conf/app.properties) 的
MailHog 行（`host=127.0.0.1 port=1025 tls.mode=none from=noreply@examples/basic/wiring_test.go.com`），并启动
`docker compose -f examples/basic/wiring_test.go/docker-compose.yml up -d`（SMTP :1025，Web UI :8025）。

**验证**（与 examples/basic/wiring_test.go 自身的断言同构）：

```bash
go run .                                          # 启动；观察 "mailer created host=..." 日志
curl -s :8025/api/v2/messages | jq .total         # MailHog：>=1 封已投递
curl -s :8025/api/v2/messages | jq '.messages[0].Content.Headers'   # 收件人、主题、附件
curl -s 'http://127.0.0.1:16686/api/traces?service=demo' | jq '.data[0].spans[].operationName'  # "mail.send"（example-otel 拓扑）
```

---

## 2. 装配与时序

### 2.1 Bean 生命周期

```
import starter-mail
  └─ init(): gs.Module(OnProperty("spring.mail"), ...)  [每个 spring.mail.<name> 一个实例]

gs.Run()
  ├─ 配置绑定：conf.BindEach("${spring.mail}") → spring.mail.<name>.* → Config
  │   （每个条目；value tag，host 由 errutil.RequireField 强制）
  ├─ newMailer：解析 auth（仅 username 非空时）→ TLS mode → mail.NewClient
  ├─ 探测（ping=true 时）：client.DialWithContext（受 timeout 约束）后 Close
  │     └─ host/port/auth/TLS 配错 ⇒ 启动报错，拒绝拉起（源码注释：
  │        "so a misconfiguration surfaces at boot rather than on the first send"）
  ├─ 构造期应用治理：exec = center.ExecutorFor("mail", label)
  ├─ bean 就绪：*Mailer 注入所有 `autowire:"<name>"` 处
  ├─ Run / 服务：无后台 goroutine、无连接池
  └─ SIGTERM：destroy hook 关闭 resilience 执行器（SMTP 客户端不持有存活资源）
```

此处用 `gs.Module`（而非 `gs.Group`）是为了让构造函数在配置之外还能接住注入的
`*outbound.Runtime`（变量 `center`）。SMTP 客户端每次 Send 自行拨号并关闭，没有连接池
要释放——`Destroy` hook 唯一释放的是 resilience 执行器。

### 2.2 一次发送的逐层走读

`Mailer.Send(ctx, msgs...)`（starter.go:169）：

1. **构建阶段** —— 对每条消息执行 `m.build(msg)`：解析 From（`msg.From` → 否则用
   mailer 配置的 `from`；两者皆空报 "no From address"）；经 go-mail 解析器校验 To
   （必填）、Cc、Bcc；组装正文——Text+HTML ⇒ `multipart/alternative`（收件端客户端
   自选最丰富部分），仅 HTML ⇒ HTML 正文，否则纯 Text；附件从内存字节挂载
   （`AttachReader`）。
2. **投递阶段** —— 单次 `DialAndSendWithContext` 开一条 SMTP 连接发完全部消息后关闭。
   部分失败语义归 go-mail；starter 只把错误包一层 `errutil.Explain(err, "mail: send failed")`。
3. **声明** —— `Send` 把本次批量发送的语义身份
   （`chain.Operation`：span 名 `mail.send`、指标前缀 `email.client`、有界 label
   `email.system=smtp` / `email.operation=send`、批量大小作为 `Detail`）
   经 `chain.WithOperation` 放到 context 上，把投递交给 mailer 的 resilience 执行器。
   重试不在调用方声明——它只由治理文档配置。发送只 **声明**，自身不发任何信号。身份走签名，
   命名走 ctx。
   - detail 是**收件人数量，绝不是收件人地址或主题**：二者都是个人数据，而失败的发送会
     无条件在 Warn 级别写出 detail —— 地址会在发送正出问题时被记下来。它们留在调用方
     自己的记录里。
   - **发送不能被重试**：重发是第二封邮件，不是第二次尝试，所以治理文档不应给该 label
     配置重试调度。见 §2.3。
4. **发射（resilience 层）** —— 执行器链上的 observe 包裹层是唯一**发射点**：它开启调用
   span `mail.send`（覆盖全部 attempt），记录调用级 `email.client.operation.duration`、
   尝试级 `email.client.attempt.duration` 直方图（下游自身每次尝试的耗时）、在途
   `email.client.active_requests` gauge，以及 `resilience.client.calls` 计数器，并为每次
   发送写一行访问日志，走 `mail`/`access` tag，携带声明的 `email.*` 字段加 `status`、
   `duration_ms`（失败时另有 `error`）。发射点按此分级：失败 → Warn，成功且带 detail →
   Debug，成功且无 detail → Info。一次发送必然携带收件人数量，故成功发送记 Debug。不引入
   starter-otel 时 OTel 全局是 no-op——线上零字节，也不告警。

span、指标与访问日志**全都活在** `Send` 路由经过的那个执行器内部，因此无论调用方有没有
持开 span，一次发送都会被度量——没有需要记住的调用侧夹持。

### 2.3 重试语义：只由治理配置

重试只由治理文档配置。mail 的 label（`mail:<name 或 host>`）不应配置重试调度，因为一次
重试就是第二封邮件，下游任何环节都收不回来。调用方代码本身也无法声明重试，所以默认只发
一次；如果推了调度，那是写配置的人自己的决定。超时、限流、熔断、隔舱仍然生效。

---

## 3. 逐 key 行为参考

前缀 `spring.mail.<name>.*` —— 绑定进 ctor 的 `Config`（config.go），因此这些 key
**带实例前缀**。（本 starter 无 wrapper 字段 value tag，不存在顶层 key。）前缀即
实现名，因此每个条目都是一个实例，由 `conf.BindEach` 直接绑定；不存在 `backend`
判别字段。

| Key | 类型 | 默认值 | 行为 / 联动 | 配错后果 |
|-----|------|--------|-------------|----------|
| `host` | string | — | **必填**（newMailer 里 `errutil.RequireField`）。无 localhost 兜底。 | 缺失 → 启动即失败，报必填字段错误。 |
| `port` | int | 587 | 传给 `mail.WithPort`。 | ⚠ 465 不配 `tls.mode=tls` → 对隐式 TLS 服务器说明文 → 启动拨号失败；587 配 `tls.mode=tls` 同理失败。 |
| `username` | string | — | 非空则开启 SMTP 认证并使用 `password`；空 ⇒ `WithSMTPAuth(SMTPAuthNoAuth)`（匿名）。 | 只配 password 不配 username 会被静默忽略。 |
| `password` | string | — | 仅 username 非空时生效。 | 密码错误 → 启动拨号失败（ping=true 时）。 |
| `auth-type` | string | auto | `auto`\|`plain`\|`login`\|`cram-md5`（parseAuthType，大小写不敏感；接受 `crammd5` 别名）。仅 username 非空时读取。 | 未知值 → 启动报错并列出合法值。 |
| `from` | string | — | 默认发件人；逐消息的 `Message.From` 可覆盖。 | 空 from + 消息不带 From → Send 时报错（非启动期）。 |
| `timeout` | duration | 10s | 同时约束启动探测（ping=true 时）与每次发送的拨号（`WithTimeout` + 探测 context）。 | 过小 → 慢中继上出现伪启动/发送超时。 |
| `ping` | bool | false | 可选启动探测：`DialWithContext` 后 `Close`，host/port/auth/TLS 错则中止启动 [starter.go:171-180]。 | true → 三元组错则中止启动；false → 首次 Send 才暴露。 |
| `ping-timeout` | duration | `1500ms` | `ping` 启动探测的预算：一次拨号 + TLS 握手 + 鉴权 + 一个最简请求。只在握手确实慢时调大；服务端没起来应该关 `ping`，而不是拉长等待。 | 太小 → 握手慢的后端启动失败；太大 → 后端宕机时启动缓慢。 |
| `tls.mode` | string | starttls | `starttls`（空值同义，强制升级）\| `tls`/`ssl`（隐式 TLS）\| `none`（明文，仅测试）。未知 → 启动报错。 | 生产用 `none` 会明文送凭据；mode 与 port 不匹配 → 启动期拨号失败。 |
| `tls.insecure-skip-verify` | bool | false | 为 true 时安装 `InsecureSkipVerify` 的 TLS 配置（ServerName=host）。 | 仅测试可用；生产等于接受伪造证书——静默 MITM 暴露。 |

`value:"${tls}"` 子结构绑定意味着 `tls.*` key 也在同一实例前缀下
（`spring.mail.<name>.tls.mode`），不在顶层。

---

## 4. 验证与故障演练

### 4.1 投递演练（MailHog，与 examples/basic/wiring_test.go/check.sh 同路径）

```bash
cd examples/basic/wiring_test.go && docker compose up -d && go run .      # 打印 "mail sent and delivered OK"
curl -s :8025/api/v2/messages | jq '.total'                          # 1
curl -s :8025/api/v2/messages | jq '.messages[0].To'                 # alice, bob, carol
```

examples/basic/wiring_test.go 在发送 To×2 + Cc×1、带一个附件的一封邮件后断言 `total >= 1`
（main.go runTest）。

### 4.2 ping 演练

把 `spring.mail.notify.port=9999`（无监听）、加上
`spring.mail.notify.ping=true` 后启动：启动中止并报
`mail: startup dial to ...:9999 failed`。这是可选姿态——探测（newMailer，
starter.go:171-180）的存在让运维在需要时把坏配置拦在首次发送之前；不加 `ping=true`
则同样配置照常启动，首次 Send 才失败。

### 4.3 TLS 姿态演练

将 `host/port` 指向真实提交服务器并故意配错 `tls.mode`（如对只收 STARTTLS 的 587 端口
配 `none`）并设 `ping=true`：启动在探测处失败；改回 `starttls` 即可启动。探测执行与 Send
相同的协商，因此 TLS mode 错误免费被拦截。

### 4.4 Trace 演练（example-otel）

```bash
cd example-otel && docker compose up -d && go run .   # examples/basic/wiring_test.go 自带断言 Jaeger 中有 trace
curl -s 'http://127.0.0.1:16686/api/traces?service=mail-otel-example&limit=1' | grep '"data":\['
```

可读 span 字段：operation `mail.send`、属性 `email.system=smtp`、`email.operation=send`、
声明的 detail `email.recipients.count`，以及 `status`；失败时有 error 事件 +
status Error。span 由 resilience 发射点（执行器链上的唯一发射点）开启，不由 starter 发。

### 4.5 From 回退演练

配置里去掉 `from`，应用发送的 `Message` 也不带 `From` → 每次 Send 返回
`mail: no From address (set message.From or spring.mail...from)`。任一侧补回即恢复。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|----------|------|
| 启动中止："startup dial ... failed" | host/port 错误、服务未起、或 TLS mode 与端口不匹配 | 修好三元组（port ↔ tls.mode ↔ 服务器能力）；报错里带 host:port。 |
| 启动中止："unknown tls mode / auth-type" | 枚举值拼写错误 | 用 starttls\|tls\|none 与 auto\|plain\|login\|cram-md5（大小写不敏感）。 |
| 启动中止：required field host | 缺 `spring.mail.<name>.host` | 补上；没有 localhost 默认值。 |
| Send 报 "no From address" | 配置 `from` 与 `Message.From` 皆空 | 任设其一（消息侧优先）。 |
| Send 报 "message has no recipients" | `To` 为空 | To 必填；只有 Cc/Bcc 不够。 |
| 启动正常、之后 "send failed" | 中继重启 / 凭据过期 / timeout 过小 | 调大 `timeout`；探测只证明启动期健康——见 §6 嫌疑。 |
| 附件丢失 | Data 传 nil 或只给了文件名 | Attachment 是名字+字节；mailer 从不读磁盘。 |
| 完全没有 span | 未引入 starter-otel | 引入 starter-otel 即可；resilience 发射点会自动开启发送的 span，无需调用侧夹持。 |

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key 总数 | 11（含 2 个 `tls.*`） |
| 其中必填 | 1（host） |
| quickstart 前置外部依赖 | 1（SMTP 服务器 / MailHog） |
| "注意/坑" 条数 | 4 |

设计嫌疑清单：
- 有可选启动拨号探测却无健康检查——探测结果不暴露到运行时；启动期健康与稳态健康被混同。
- 可选 ping 探测使每次启动对每个实例做一次 SMTP 登录，对配额受限的中继
  （如 verified-sender API）有成本；可接受但实例数放大时要记得。
- `port` ↔ `tls.mode` 耦合只靠探测隐式校验——启动错误若能点名这组配对，
  可省一轮排障。
