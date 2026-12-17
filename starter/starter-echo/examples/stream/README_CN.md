# starter-echo Example

[English](README.md) | [中文](README_CN.md)

一个实例，用 echo 原生的流式原语提供 server-sent events 流。`GET /ticks` 发出 N 个事件，一次一个，然后结束
响应。starter 只拥有监听器——它的写超时约束的是整个响应，所以这个实例把它调大了。

## 验证

`check.sh` 在进程内运行示例，示例从外部断言这条流：请求五个事件，按序到达，随后流结束；第一个事件远在
最后一个事件该到之前就到了（事件产生即刷新，没有缓冲）；默认是三个事件；`count=11` 在写出任何事件之前
就以 400 被拒。`check.sh` 要求 `SMOKE OK` marker，最后确认监听端口已释放。

## 功能

- **SSE 路由**：`GET /ticks?count=N` 应答 `text/event-stream`，对 `0..N-1` 的 `i` 发出
  `event: tick` / `data: {"seq":i,"tick":"tick-i"}`
- **逐事件刷新**：每个事件产生时即写入并刷新，间隔 50ms
- **入参有界**：`count` 默认为 3；`1..10` 之外返回 400 JSON 错误
- **更大的写超时**：本实例设置 `spring.echo.api.write-timeout=60s`

## 写超时就是流的长度

server-sent events 响应是一条保持打开的 HTTP/1.1 chunked 响应，直到处理器返回才结束。`http.Server.WriteTimeout`
从请求开始量到响应结束，所以 starter 默认的 `5s` 会把任何更长的流在半路切断。提供流式服务的实例自己调大
这个键：

```properties
spring.echo.api.addr=127.0.0.1:8043
spring.echo.api.driver=api
spring.echo.api.write-timeout=60s
```

它是监听器的属性，所以是 server 级的：按这个实例要服务的最长流来选。

## 流是怎么写的

这个版本的 echo 没有 `c.SSEvent`，而 `c.Stream` 只是把一个现成的 `io.Reader` 拷进响应、读之间不刷新——
客户端要等处理器结束时才一次性看到整条流。所以处理器自己写 SSE 帧，并通过 `c.Response()` 刷新：

```go
res := c.Response()
res.Header().Set(echo.HeaderContentType, "text/event-stream")
res.WriteHeader(http.StatusOK)
for i := 0; i < count; i++ {
	time.Sleep(tickInterval)
	fmt.Fprintf(res, "event: tick\ndata: %s\n\n", data)
	res.Flush()
}
```

## 配置

`conf/app.properties`：

```properties
spring.http.server.enabled=false

spring.echo.api.addr=127.0.0.1:8043
spring.echo.api.driver=api
spring.echo.api.write-timeout=60s
```

## 手动测试

终端 1，启动服务并保持运行：
```bash
cd starter/starter-echo/examples/stream
go run . -manual
```

终端 2，执行验证命令：
```bash
curl -i 'http://127.0.0.1:8043/ticks?count=5'
# -> 200，Content-Type: text/event-stream，五个事件逐个到达，然后响应结束：
# event: tick
# data: {"seq":0,"tick":"tick-0"}

curl -i 'http://127.0.0.1:8043/ticks?count=11'
# -> 400，{"error":"count must be 1..10"}
```

验证完成后按 Ctrl+C 停止服务。

## 冒烟测试

```bash
./check.sh
```

`check.sh` 通过 `scripts/smoke/lib.sh` 构建并运行示例。示例用 `gs.RunSmoke` 自断言上面每个功能，
最后打印 `SMOKE OK`；`check.sh` 要求这个 marker，然后确认优雅退出后 8043 端口不再接受连接。
退出码 0 表示通过。不需要任何外部服务。
