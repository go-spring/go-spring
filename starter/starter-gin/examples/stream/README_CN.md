# starter-gin Example

单实例，用 gin 原生的流式 API（`c.Stream` 配 `c.SSEvent`）提供 server-sent-events 流。`GET /ticks`
逐个发出 N 个事件，然后结束响应。starter 只拥有监听器——而它的写超时约束的是整个响应，所以这个实例
把它调大了。

## 验证

`check.sh` 在进程内运行示例，示例从外部断言这条流：请求五个事件，按序到达后流结束；第一个事件远在
最后一个该发的时间之前就到了（事件是产生一个就刷一个，不是攒着一起发）；默认是三个事件；
`count=11` 在写出任何事件之前就以 400 拒绝。`check.sh` 要求 `SMOKE OK` marker，最后确认监听端口
已释放。

## 功能

- **SSE 路由**：`GET /ticks?count=N` 返回 `text/event-stream`，对 `0..N-1` 的每个 `i` 发出
  `event: tick` / `data: {"seq":i,"tick":"tick-i"}`
- **逐事件刷新**：每个事件产生后立即写入并 flush，间隔 50ms
- **入参有界**：`count` 默认 3；不在 `1..10` 内返回 400 JSON 错误
- **更大的写超时**：本实例设置 `spring.gin.api.write-timeout=60s`

## 写超时就是流的长度上限

一个 server-sent-events 响应是一个保持打开的 HTTP/1.1 chunked 响应，直到 handler 返回才结束。
`http.Server.WriteTimeout` 从请求开始算到响应结束，所以 starter 默认的 `5s` 会把任何更长的流从中间
截断。提供流式服务的实例自己把这个键调大：

```properties
spring.gin.api.addr=127.0.0.1:8034
spring.gin.api.driver=api
spring.gin.api.write-timeout=60s
```

它是监听器的属性，所以是 server 级的：按这个实例打算服务的最长一条流来定。

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.gin.api.addr=127.0.0.1:8034
spring.gin.api.driver=api
spring.gin.api.write-timeout=60s
```

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-gin/examples/stream
go run . -manual
```

终端 2，执行验证命令：
```bash
curl -i 'http://127.0.0.1:8034/ticks?count=5'
# -> 200，Content-Type: text/event-stream，五个事件逐个到达，然后响应结束：
# event: tick
# data:{"seq":0,"tick":"tick-0"}

curl -i 'http://127.0.0.1:8034/ticks?count=11'
# -> 400，{"error":"count must be 1..10"}
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `gs.RunSmoke` 自断言上面每个功能，
最后打印 `SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 8034 端口不再接受连接。
退出码 0 表示通过。不需要任何外部服务。
