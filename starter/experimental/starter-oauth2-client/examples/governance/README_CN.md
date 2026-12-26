# starter-oauth2-client governance 示例

展示通过 `source.FileSource` 从 `conf/*.properties` 读取出向治理规则，并在运行中
热更新到正在使用的 OAuth2 客户端业务传输层。规则针对 registration 的服务标签
`oauth2:downstream`：

- `conf/timeoutretry.properties` —— 超时/重试：收紧超时后慢调用超时失败
  （`chain.ErrCallTimeout` 或底层的 `context.DeadlineExceeded`）；恢复预算后同一
  调用重新成功。关闭重试时一次性 503 会使调用失败，开启一次重试后可以恢复。
- `conf/breaker.properties` —— 熔断：阈值为 1 时一次超时失败就会打开熔断，下一次
  调用直接返回 `chain.ErrCircuitOpen`；推送新规则会重置熔断表。

冒烟在应用运行期间改写这些规则文件，证明规则无需重启即可生效。这里是**治理规则**
热更新；普通应用配置热更新使用 `gs.Dync[T]` + `gs.RefreshProperties`，由
`starter-config-*` 示例演示。

示例在进程内启动授权服务器（:9421）与受保护资源（:9422），不需要外部身份
provider 或 docker。

兄弟示例：`../basic`（最小客户端用法）与 `../observability`（trace 导出、指标与
actuator 探针）。

## 运行

```bash
./check.sh
```
