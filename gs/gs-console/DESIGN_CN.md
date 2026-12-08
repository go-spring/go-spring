# gs-console 设计说明

`gs-console` 位于 `gs/` 工具层，是遵循外部工具协议的独立命令（`gs console`）。它是一个无状态、基于浏览器的治理规则发布器，刻意不做成带持久化的控制面平台。

## 职责边界

- **负责**：6 个控制面根的文档编辑页、与 source starter 对齐的默认地址推导、基于 `source.Parse[T]` 的发布前校验、`file` / `etcd` / `nacos` 的薄 `Get`/`Put` 适配，以及 `/governance` 跨域代理。
- **不负责**：持久化存储、权限体系、审计日志、历史版本与灰度发布——这些仍归配置中心（Nacos / etcd / Git）。
- **不进业务进程**：它是独立的开发/运维工具，不属于 `starter/`，不注册任何 bean。

## 关键设计

- **校验单一事实源**：`validate.go` 直接调用 `cloud/governance/capability/source.Parse[T]` 绑定 6 个真实文档类型（`loadbalance.Settings`、`resilience.TimeoutRetrySettings`、`resilience.RateLimitSettings`、`resilience.BreakerSettings`、`admission.Settings`、`fault.Document`），不在前端复制一套会漂移的校验逻辑。
- **单一后端接缝**：`Publisher`（`Get`、`Put`）隔离 HTTP API 与具体后端；`Dispatcher` 按 `BackendConfig.Kind` 分发，未知后端立即报错。
- **按请求短连接**：`etcd` 与 `nacos` 每次请求按超时建立并关闭客户端，用户在页面切换地址或凭证时不留悬空连接或后台 goroutine；Nacos SDK 的 log/cache 重定向到系统临时目录，不污染当前工作目录。
- **本地文件原子写**：`filePublisher.Put` 写同目录临时文件后 `os.Rename`，避免 `source.FileSource` 读到半截文件。
- **零前端构建链**：`web/index.html` 通过 `//go:embed` 内嵌，零外部依赖，内网离线可用。
