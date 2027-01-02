# starter-s3 governance 示例

展示通过 `source.FileSource` 从 `conf/*.properties` 读取出向治理规则，并在运行中
热更新到正在使用的 S3 客户端：

- `conf/timeoutretry.properties` —— 超时/重试：收紧超时后慢上传超时
  （`chain.ErrCallTimeout` 或 `context.DeadlineExceeded`；minio 在请求体流式发送
  期间遵循 context 取消）；恢复预算后上传成功。
- `conf/breaker.properties` —— 熔断：阈值为 1 时一次超时失败就会打开熔断，下一次
  调用直接返回 `chain.ErrCircuitOpen`；推送新规则会重置熔断表。
- `conf/ratelimit.properties` —— 限流：运行中推送收紧的规则后，突发调用会部分返回
  `chain.ErrRateLimited`。

慢上传通过延迟 reader 实现，不需要额外容器。starter 在装配时设
`minio.MaxRetry = 1`（进程级），关掉 minio-go 默认的内部请求重试，否则会掩盖治理层的
拒绝；重试策略归治理层所有。规则的服务标签是客户端配置的 `s3:127.0.0.1:19000`。

> 需要 MinIO 服务运行。`check.sh` 通过 docker compose 在独立的
> `gs-s3-governance` 项目下启动 MinIO。

## 运行

```bash
./check.sh
```
