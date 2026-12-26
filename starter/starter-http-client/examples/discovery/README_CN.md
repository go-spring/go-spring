# starter-http-client discovery 示例

展示生成的客户端按逻辑服务名寻址而不是固定地址：`conf/app.properties` 设置
`service-name=greet-svc` 与 `discovery=static`，静态发现后端解析出两个进程内
后端，客户端在两者之间轮询（通过 `servedBy` 观察）。

## 运行

```bash
./check.sh
```

不需要 docker：示例在进程内启动两个后端，冒烟确认两个实例都被访问后退出。
