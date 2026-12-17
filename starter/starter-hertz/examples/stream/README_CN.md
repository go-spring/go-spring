# starter-hertz Example

单实例，用 hertz 的 body 流式输出（`SetBodyStream` 接一根 pipe）提供 server-sent-events 流。`GET /ticks`
逐个发出 N 个事件，然后结束响应。starter 只拥有监听器——而它的写超时约束的是整个响应，所以这个实例
把它调大了。

## 验证

`check.sh` 在进程内运行示例，示例从外部断言这条流：请求五个事件，按序到达后流结束；第一个事件远在
最后一个该发的时间之前就到了（事件是产生一个就转发一个，不是攒着一起发）；默认是三个事件；
`count=11` 在写出任何事件之前就以 400 拒绝。`check.sh` 要求 `SMOKE OK` marker，最后确认监听端口
已释放。

## 功能

- **SSE 路由**：`GET /ticks?count=N` 返回 `text/event-stream`，对 `0..N-1` 的每个 `i` 发出
  `event: tick` / `data: {"seq":i,"tick":"tick-i"}`
- **逐事件转发**：每个事件产生后立即写入响应 body 流，间隔 50ms，hertz 读到多少就转发多少
- **入参有界**：`count` 默认 3；不在 `1..10` 内返回 400 JSON 错误
- **更大的写超时**：本实例设置 `spring.hertz.api.write-timeout=60s`

## 这条流是怎么写出来的

hertz 的 RequestContext 上没有 SSE 辅助函数：响应用 `SetBodyStream` 产生。handler 立即返回，把一根
`io.Pipe` 的读端设为 body 流（`-1`：读到 EOF），另一个协程往写端每次写一个事件。hertz 每读到一块就
转发一块，事件正是在产生的那一刻到达客户端的。客户端断开时 hertz 关闭 body 流；流的 `Close` 同时关闭
写端，协程的下一次写入因此失败，而不是永远阻塞下去。

```go
pr, pw := io.Pipe()
c.Response.Header.SetContentType("text/event-stream; charset=utf-8")
c.SetBodyStream(&bodyStream{Reader: pr, writer: pw}, -1)
go writeTicks(pw, count)
```

## 写超时就是流的长度上限

一个 server-sent-events 响应是一个保持打开的 HTTP/1.1 chunked 响应，直到 body 流结束才关闭。引擎的
写超时从请求开始算到响应结束，所以 starter 默认的 `5s` 会把任何更长的流从中间截断。提供流式服务的
实例自己把这个键调大：

```properties
spring.hertz.api.addr=127.0.0.1:8056
spring.hertz.api.driver=api
spring.hertz.api.write-timeout=60s
```

它是监听器的属性，所以是 server 级的：按这个实例打算服务的最长一条流来定。

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.hertz.api.addr=127.0.0.1:8056
spring.hertz.api.driver=api
spring.hertz.api.write-timeout=60s
```

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-hertz/examples/stream
go run . -manual
```

终端 2，执行验证命令：
```bash
curl -i 'http://127.0.0.1:8056/ticks?count=5'
# -> 200，Content-Type: text/event-stream，五个事件逐个到达，然后响应结束：
# event: tick
# data: {"seq":0,"tick":"tick-0"}

curl -i 'http://127.0.0.1:8056/ticks?count=11'
# -> 400，{"error":"count must be 1..10"}
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `gs.RunSmoke` 自断言上面每个功能，
最后打印 `SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 8056 端口不再接受连接。
退出码 0 表示通过。不需要任何外部服务。
