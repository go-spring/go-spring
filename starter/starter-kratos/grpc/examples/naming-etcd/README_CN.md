# starter-kratos/grpc naming-etcd 示例

[English](README.md) | [中文](README_CN.md)

## 展示内容

原生 kratos 服务注册。`OptionsFunc` 返回 `kratos.Registrar(etcd.New(cli))` 这个原生 `kratos.Option`，应用启动时把 `{name, endpoints}` 发布到 etcd，停止时撤销 lease。自测用同一 registry 反查名字并调用发现到的 endpoint。

## 配置

```properties
# Disable Go-Spring's built-in HTTP server so the kratos server owns its ports.
spring.http.server.enabled=false

# The native kratos etcd registrar publishes this name; the self-test
# resolves it back through the same registry.
spring.kratos-grpc.api.addr=127.0.0.1:18141
spring.kratos-grpc.api.name=kratos-naming
spring.kratos-grpc.api.register-func=apiRegister

# The etcd endpoint the OptionsFunc builds the native registry from. Matches
# docker-compose.yml.
kratos.naming.etcd=127.0.0.1:2379
```

## 手动验证

```bash
docker compose up -d etcd ; go run .   # 然后 etcdctl get --prefix /microservices/kratos-naming
```

`RunSmoke` 支持 `-manual`，保持进程运行以便交互验证：

```bash
go run . -manual
```

## 冒烟测试

```bash
./check.sh
```

需要真实 etcd。`check.sh` 启动 `docker-compose.yml`，运行示例，要求 `SMOKE OK`，并断言关闭后 etcd key `/microservices/kratos-naming` 已被撤销；docker 不可用时优雅跳过。
