# starter-oauth2-resourceserver 使用说明 — 参考手册

详细使用参考。概览见 [README.md](README.md)。所有行为声明均经 starter 源码核对
(`starter.go`、`config.go`、`jwks.go`、`validator.go`)并锚定可运行的
[examples/basic/wiring_test.go/](examples/basic/wiring_test.go/)。**JWT 声明语义见 [RFC 7519](https://datatracker.ietf.org/doc/html/rfc7519)、
发现机制见 [OIDC Discovery](https://openid.net/specs/openid-connect-discovery-1_0.html) 与
[RFC 8414](https://datatracker.ietf.org/doc/html/rfc8414)**——以下全部是 go-spring 增量:
绑定、bean、fail-fast 装配、密钥来源纪律。

**激活条件**:一个前缀族。`spring.security.oauth2.resourceserver.jwt.<name>` 下每个条目
一个 `*Validator`,导出为 `security.TokenValidator`;前缀即实现名,`conf.BindEach`
绑定每个条目,没有 `backend` 判别器。空表什么都不注册。**每条目恰好一个密钥来源**
(`issuer-uri` / `jwk-set-uri` / `public-key(-file)` / `secret`),零个或多个在配置绑定期失败。

---

## 1. 完整工程示例

一个接受授权服务器签发的 Bearer Token 的 orders API。examples/basic/wiring_test.go 就是这个布局,并且
在进程内自带一个假 IdP(发现文档 + JWKS,可轮换密钥),零外部依赖:

```
examples/basic/wiring_test.go/
├── go.mod
├── main.go            # 应用:三个条目,一个 mux
├── idp.go             # 仅示例:进程内假授权服务器
├── wiring_test.go     # 装配校验(毫秒级)
└── conf/
    └── app.properties
```

**conf/app.properties**——三种密钥来源各一个条目:

```properties
# 共享 HMAC 密钥
spring.security.oauth2.resourceserver.jwt.hmac.secret=example-shared-secret
spring.security.oauth2.resourceserver.jwt.hmac.audiences=example-api

# 直接给 JWKS 端点
spring.security.oauth2.resourceserver.jwt.remote.jwk-set-uri=http://127.0.0.1:9091/jwks
spring.security.oauth2.resourceserver.jwt.remote.audiences=example-api

# 经 OIDC 发现解析,同时钉死 iss
spring.security.oauth2.resourceserver.jwt.oidc.issuer-uri=http://127.0.0.1:9091
spring.security.oauth2.resourceserver.jwt.oidc.audiences=example-api
```

**main.go**——注入接缝,与中间件组合:

```go
gs.Provide(func(hmac, remote, oidc security.TokenValidator) *gs.HttpServeMux {
    mux := http.NewServeMux()
    for name, v := range map[string]security.TokenValidator{"hmac": hmac, "remote": remote, "oidc": oidc} {
        sub := http.NewServeMux()
        sub.HandleFunc("/me", func(w http.ResponseWriter, r *http.Request) {
            a, _ := security.FromContext(r.Context())
            fmt.Fprintf(w, "hello %s", a.Principal.Subject)
        })
        mux.Handle("/"+name+"/", http.StripPrefix("/"+name, StarterHTTPServer.Authenticate(v, true)(sub)))
    }
    return &gs.HttpServeMux{Handler: mux}
}, gs.IndexArg(0, gs.TagArg("hmac")), gs.IndexArg(1, gs.TagArg("remote")), gs.IndexArg(2, gs.TagArg("oidc")))
```

**验证**(与 `examples/basic/wiring_test.go/check.sh` 同构):

```bash
bash examples/basic/wiring_test.go/check.sh
# 预期输出包含:
#   Response from resource server: rejected missing, forged, wrong-audience,
#   alg-confused and foreign-issuer tokens; verified hmac, jwk-set-uri and
#   issuer-uri tokens; picked up a rotated key without restart
```

---

## 2. 装配与时序

### 2.1 bean 生命周期

```
import starter-oauth2-resourceserver
  └─ gs.Module(OnProperty("spring.security.oauth2.resourceserver.jwt"))
        └─ 每个 <name>:c.source() 校验 → Provide(newValidator).Name(<name>).As[security.TokenValidator]()
gs.Run()
  ├─ 配置绑定:每条目恰好一个密钥来源,否则绑定期报错
  ├─ bean 构造:newValidator
  │     ├─ 解析密钥来源;algorithm 与来源不符 → 报错
  │     ├─ issuer-uri:立刻读发现文档(失败即启动失败),校验文档 issuer
  │     └─ jwk-set-uri / issuer-uri:只建 jwksCache,不拉 JWKS
  ├─ 请求期:首次校验触发 JWKS 拉取;之后走缓存
  └─ 停机:无 destroy(无 goroutine、无独占连接)
```

### 2.2 一次校验,逐层走读

`Authenticate(v, true)` 之后的 `v.Validate(ctx, token)`:

1. `jwt.Parser.ParseWithClaims`:按来源限定算法集合(非对称来源永不接受 HS*),
   `exp`/`nbf`/`iat` 加 `leeway`,`iss`(配置了 issuer 或 issuer-uri)。
2. keyfunc:
   - `secret` / `public-key`:直接返回本地密钥。
   - `jwk-set-uri` / `issuer-uri`:按 header `kid` 查 `jwksCache`;从未加载、
     过了 `jwks-refresh`、或 `kid` 未知 → 重拉(距上次尝试不足 1s 则不重拉)。
     重拉失败且已有缓存 → 打 Warn,继续用缓存;无缓存 → 报错。
3. `audiences` 非空时要求 `aud` 命中任一。
4. `scope-claim`/`roles-claim`(字符串或数组)展平为 `Authorities`,返回已认证的
   `security.Authentication`。

---

## 3. 逐 key 行为参考

| Key | 类型 | 默认 | 行为/联动 | 配错的后果 |
|-----|------|------|----------|-----------|
| `issuer-uri` | string | — | 启动期读 `{issuer}/.well-known/openid-configuration`,404 再读 RFC 8414 路径;校验文档 `issuer` 等于配置值;作为期望 `iss` | 拉不到/issuer 不符 → **启动失败** |
| `jwk-set-uri` | string | — | JWKS 端点;惰性拉取 | 首个请求才暴露端点错误 |
| `issuer` | string | — | 覆盖期望 `iss` | token 的 `iss` 不符 → 401 |
| `public-key` / `public-key-file` | string | — | 静态 PEM;文件优先于内联 | 解析失败 → 启动失败 |
| `secret` | string | — | HMAC 密钥;只接受 HS* | 只接受 HS* 签名的 token |
| `audiences` | []string | — | `aud` 命中任一即可;空 = 不校验 | 不命中 → 401 |
| `algorithm` | string | 兼容集合 | 大小写不敏感;必须与来源家族兼容 | 不兼容 → 启动失败 |
| `jwks-refresh` | duration | `15m` | 缓存有效期 | — |
| `jwks-timeout` | duration | `10s` | 每次发现/JWKS 拉取的超时 | IdP 挂起时首个请求最多阻塞这么久 |
| `scope-claim` / `roles-claim` | string | `scope` / `roles` | 映射为权限的声明名 | 名字不对 → 权限为空,`Authorize` 全 403 |
| `leeway` | duration | `0` | `exp`/`nbf`/`iat` 容忍 | 多时钟部署默认 0 是隐形坑,按需给 30s~1m |
| `tls.enabled` 等 | — | 关 | 拉取发现/JWKS 的 TLS 设置(`ca-file`、`server-name`、`insecure-skip-verify`) | 私有 CA 的 IdP 不配 → 启动失败(issuer-uri)或首个请求失败 |

### 密钥来源选择

| 场景 | 用哪个 |
|------|--------|
| 标准 OIDC / OAuth2 授权服务器(Keycloak、Auth0、Authing、Okta、Azure AD…) | `issuer-uri` |
| 只发布 JWKS、没有发现文档 | `jwk-set-uri` |
| 固定公钥、不想依赖远端可用性 | `public-key(-file)` |
| 与签发方带外共享对称密钥(非 OAuth2 场景也走这里) | `secret` |

### 不透明令牌表

`spring.security.oauth2.resourceserver.opaque-token.<name>.*`,每条目一个 `*OpaqueValidator`,
同样导出为 `security.TokenValidator`:

| Key | 类型 | 默认 | 行为/联动 | 配错的后果 |
|-----|------|------|----------|-----------|
| `introspection-uri` | string | — | RFC 7662 端点;token 放请求体(不进访问日志) | **绑定期报错**;URL 错 → 首个请求报 `introspection endpoint ...` |
| `client-id` | string | — | 资源服务器作为内省客户端的身份 | **绑定期报错** |
| `client-secret` | string | — | 空 = `none`,只发 client_id | 错 → 首个请求报 `rejected client` |
| `client-auth-method` | string | `basic` | `basic`(Basic 头)/`post`(body)/`none` | 与授权服务器要求不符 → 同上 |
| `audiences` | []string | — | 内省结果的 `aud`(字符串或数组)命中任一 | 不命中 → 401 |
| `subject-claim` / `scope-claim` / `roles-claim` | string | `sub` / `scope` / `roles` | 身份与权限的字段名 | 名字不对 → 主体为空 / 权限为空 |
| `cache-ttl` | duration | `0` | 正面结果缓存;负面永不缓存 | 设得接近访问令牌 TTL → 撤销后有最长 cache-ttl 的窗口 |
| `timeout` | duration | `3s` | 每次内省的超时 | — |
| `tls.*` | — | 关 | 调内省端点的 TLS | 私有 CA 不配 → 首个请求失败 |

一次校验:`POST introspection-uri`(token + `token_type_hint=access_token`)→ 非 200 或解码失败
→ 报错;`active=false` → 报错;`audiences` 非空时 `aud` 必须命中;`sub`/`scope`/`roles` 映射为
`Authentication`。默认不缓存,撤销在授权服务器侧即时生效。

---

## 4. 验证与故障演练

```bash
bash examples/basic/wiring_test.go/check.sh    # 断言:401/200/403 路径、三种来源、算法混淆拒绝、密钥轮换
cd examples/basic/wiring_test.go && go test ./  # 装配校验
```

演练:

- **密钥轮换**:examples/basic/wiring_test.go 已覆盖——假 IdP 换 key 后,新 token 首次请求即通过,旧 key 的
  token 401。自己试时注意重拉节流是 1s,换 key 后等 1s 再发。
- **IdP 宕机**:起一个只返回 500 的 JWKS 端点替换 `jwk-set-uri`;已缓存的 key 继续可用,
  日志里有 `JWKS reload failed, serving cached keys`。
- **同进程 IdP**:`jwk-set-uri` 指回本进程 `/jwks` 不会死锁(惰性);`issuer-uri` 指回本进程
  会,因为发现文档是启动期读的——那是把发现做成 fail-fast 的代价。

---

## 5. 排障表

| 症状 | 可能原因 | 处置 |
|------|---------|------|
| 启动报 `no verification key source configured` | 该实例没配 key | 补 `issuer-uri` / `jwk-set-uri` / `public-key(-file)` / `secret` |
| 启动报 `multiple verification key sources configured` | 如 `secret` + `issuer-uri` 同设 | 只留一组 |
| 启动报 `issuer ... publishes no discovery document` | issuer 挂了 / URL 错 / TLS 问题 | 修 `issuer-uri`;私有 CA 配 `tls.ca-file`;查 `jwks-timeout` |
| 启动报 `discovery document for ... advertises issuer ...` | issuer-uri 与文档不一致 | 以文档的 `issuer` 为准改配置 |
| 启动报 `algorithm ... is not compatible` | pin 与 key source 家族矛盾 | `algorithm` 对齐 source |
| 首个请求报 `fetch JWKS ...` | `jwk-set-uri` 不可达 | 端点对不对;IdP 起了没 |
| 所有请求 401 | issuer/audience/algorithm 不匹配或 key 不对 | 核对 `iss` vs `issuer-uri`、`aud` vs `audiences`、铸 token 的 key |
| token 换版后权限全 403 | authority claim 改名 | 比对 `scope-claim`/`roles-claim` |
| 新轮换 key 的 token 401 | 1s 节流窗口内 | 等 1s 重试;确认新 key 已发布 |
| 完全没注册 validator bean | 前缀拼错 / 表为空 | key 必须在 `spring.security.oauth2.resourceserver.jwt.<name>.*` 下 |

---

## 6. 设计体检表

| 指标 | 数值 |
|------|------|
| 配置 key | 13 + `tls.*` |
| 必填 | 每实例恰好 1 个 key source |
| quickstart 前置外部依赖 | 0(进程内假 IdP) |
| "注意/坑"条数 | 3(leeway 默认 0、重拉节流 1s、issuer-uri 同进程自指) |

设计裁决(已定,不是嫌疑):

- **一份实现**:`starter-security-jwt` 与 `starter-oauth2-resource-server` 合并为本 starter;
  "只配共享密钥"就是 `secret` 来源。
- **`required` 不在校验器配置里**:归中间件参数,兄弟 starter 之间不再有姿态旋钮不一致。
- **发现急式、密钥惰式**:fail-fast 留给"配置写错"这种启动期能确定的事;远端可用性不进启动路径。
- **发现文档 issuer 强校验**:OIDC 规范要求,Spring 同样强制。

登记的缺口(未关闭):

- 认证失败无可观测性:401 路径没有计数/日志,安全姿态在指标里不可见。等统一的入站安全
  发射点落地,不在本 starter 自建仪器。
- 不支持 Ed25519/OKP JWK 与 ES256K 等其他曲线;需要时在 `jwk.publicKey` 扩展。
