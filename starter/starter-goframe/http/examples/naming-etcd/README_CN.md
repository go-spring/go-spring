# starter-goframe/http Naming (etcd)

[English](README.md) | [中文](README_CN.md)

一个 HTTP 条目把服务名注册进 etcd，客户端无需知道地址即可解析到该实例。

## 展示内容

**1. 注册中心在构造前设置。** `ghttp.Server` 构造时会快照 `gsvc.GetRegistry()`，
因此示例在 `init` 中安装 etcd 注册中心。

**2. `name` 就是服务名——一个进程一个 HTTP 服务。** 条目的
`spring.goframe-http.<name>.name` 既是它注册的名字，也是客户端请求的名字。它同时还是
ghttp 的 server 名，goframe 用一个进程级注册表持有这些 server：两个 HTTP 条目同名就是
同一个 server（goframe 的重复路由检查会在 Run 时报错）。HTTP 服务扩容靠更多进程注册
同一个名字，而不是加条目。

**3. ghttp 不注册回环地址。** 它注册的是自己监听的地址，`127.0.0.1` 会直接
"no endpoints found" 放弃注册；`0.0.0.0` 让它注册本机内网 IP，发现客户端才能拨通。

**4. 客户端 URL 的 host 是服务名。** `g.Client().Discovery(registry)` 把
`http://<服务名>/hello` 变成一次注册表查询：URL 的 host 从来不是网络主机。

**5. 停机时注销。** 示例断言容器停止后键已不存在且监听器已关闭。

## 配置

```properties
spring.http.server.enabled=false
spring.goframe-http.default-driver=app

spring.goframe-http.api.addr=0.0.0.0:18201
spring.goframe-http.api.name=goframe-http-naming
```

`ETCD_ADDR` 可覆盖默认的 `127.0.0.1:2379`。

## 手动测试

先启动 etcd：

```bash
docker compose up -d etcd
go run . -manual
```

另开一个终端观察注册表：

```bash
etcdctl --endpoints=127.0.0.1:2379 get /service --prefix --keys-only
```

`Ctrl+C` 停止，然后 `docker compose down -v` 关掉 etcd。

## 冒烟测试

```bash
./check.sh
```

脚本用 docker compose 启动 etcd（没有 docker 时优雅跳过），运行示例真实的
注册/解析断言，要求出现 `SMOKE OK`，并检查 SIGTERM 后端口已释放。
