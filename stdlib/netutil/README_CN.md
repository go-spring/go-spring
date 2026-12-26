# netutil

[English](README.md) | [中文](README_CN.md)

`netutil` 提供 Go-Spring 框架内部使用的网络小工具——注册与启动日志用到的
本机 IPv4 查询，以及日志、错误文本和 label 用的 URL 凭据脱敏。不是网络框架——
接口枚举、CIDR 匹配、地址解析已由 `net` 覆盖。

## 使用方式

```go
import "go-spring.org/stdlib/netutil"

ip := netutil.LocalIPv4()
safe := netutil.RedactURL("amqp://user:secret@127.0.0.1:5672/")
```

### API 列表

- `LocalIPv4() string` —— 本机第一个非回环 IPv4 地址，找不到时返回
  `"0.0.0.0"`。首次调用后缓存。
- `RedactURL(raw string) string` —— 对连接 URL 的 userinfo 密码和带凭据的
  query 参数脱敏；逗号分隔的 URL 列表逐个脱敏；非法值返回 `"(invalid url)"`。
- `RedactURLInError(err error, raw string) error` —— 把 `err` 文本里的 `raw`
  替换成脱敏形式。

## 许可证

Apache License 2.0，详见 [LICENSE](../../LICENSE)。
