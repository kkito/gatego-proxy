# Architecture

第一阶段完整设计见 `docs/superpowers/specs/2026-11-25-gatego-proxy-design.md`，TLS/认证/流式转发扩展设计见 `docs/superpowers/specs/2026-11-29-tls-admin-auth-design.md`，原始规格见 `README.md`。

## 包依赖（无环）

```
cmd/gatego-proxy
  -> internal/server
       -> internal/cert -> golang.org/x/crypto/acme/autocert
       -> internal/proxy -> internal/router -> internal/config -> internal/util
       -> internal/config
```

`proxy` 不依赖 `server`；`config` 不依赖业务层。`internal/cert` 负责证书文件存储、ACME 签发与续签、HTTP-01 challenge 和 `tls.Config` 生成。

## 端口

- HTTP 代理端口（默认 `:80`）：`httputil.ReverseProxy`，按请求 Host 精确匹配路由后转发到 HTTP/HTTPS 上游；未命中返回 404。ACME HTTP-01 challenge 路径（/.well-known/acme-challenge/）在路由匹配之前处理。
- HTTPS 代理端口（`tlsListen`，新配置默认 `:443`，空值关闭）：共用 `cert.Manager` 的 SNI 证书选择；支持 ACME 自动签发与自定义证书；启用 `acme.challenge=tls-alpn-01` 时在 `NextProtos` 提供 `acme-tls/1`。
- 管理端口（`:81`）：路由 / 证书 / 设置 API 与 Lit SPA；可选 HTTPS（`admin.tlsEnabled`），可选 HTTP Digest 登录（`auth.enabled`，MD5 HA1 存配置，nonce/nc 防重放）。管理认证只作用于该端口。

## 证书与续签

```
管理 API / SPA -> ConfigManager.Mutate(Clone + 修改证书元数据)
              -> Validate -> 原子写盘 -> 替换内存指针 -> Router.Replace
cert.Manager.RunRenewLoop(6h) -> 扫描 renewAt -> ACME Renew -> 写回 certPath/keyPath -> 更新元数据
```

证书文件存于 `~/.gatego-proxy/certs/`，权限 0600。自动签发使用 `autocert.Manager`；删除证书只移除本地文件与配置，不向 CA 吊销。

## 代理能力

- 出站 Host 优先级：`hostHeader` > `preserveHost` > 上游地址。
- 站点 Basic Auth：启用时用配置中的 HA1 校验请求，并替换上游收到的 `Authorization`。
- gzip：跳过 1xx/101、SSE/流式、已编码和小响应；`FlushInterval=-1`，Transport 无整体超时，保证 WebSocket/SSE 长连接可用。

## 配置变更

进程启动时从 `~/.gatego-proxy/config.json` 加载一次。运行中**不监听外部文件改动**，所有变更只通过管理 API / Web UI：

```
API 请求 -> ConfigManager.Mutate(Clone + 修改)
        -> Validate -> 写临时文件 + rename -> 替换内存指针
        -> onChange -> Router.Replace(新路由表) -> 立即生效
```

校验失败返回错误，不写盘、不替换内存配置。

## Stream passthrough (SNI 分流)

`TLSListen`（默认 `:443`）不再直接交给 `http.Server`：入口先读取首个 TLS ClientHello 的 SNI，再按规则分流。

```
ClientHello -> SNI 命中 streamRules?
                 是 -> TCP 原始字节流转发到 Trojan / VLESS Reality 后端（不终止 TLS）
                 否 -> 回放已读字节给 http.Server（证书、ACME、HTTP 路由逻辑不变）
```

- 透传域名不签发证书；证书域名、HTTP 路由域名与透传域名三者互斥，由配置校验保证。
- ClientHello 中 ALPN 含 `acme-tls/1` 的连接始终回退到 `http.Server`，保证 TLS-ALPN-01 续签可用。
- 同一端口号的 UDP listener 处理 Hysteria2 QUIC 流量：解析 QUIC v1 Initial 的 ClientHello 后按 SNI 转发，UDP session 按客户端地址 + 规则 ID 复用，空闲 30 秒过期；无法解析的包直接丢弃。
- **已知限制**：真实 QUIC Initial 的 CRYPTO 帧是加密的，当前实现只能解析未加密的测试向量；真实 Hysteria2 客户端的 UDP 分流尚不可用。要支持真实流量需要实现 QUIC Initial 的密钥派生与解密。
- 透传规则通过 `/api/streams` 管理，变更经 `ConfigManager.Mutate` 写盘后替换 `stream.Router`，无需重启。

## 测试

- `make test`：Go 单元测试，排除 `internal/e2e`。
- `make e2etest`：`internal/e2e` 下的 E2E（build tag `e2e`），覆盖 HTTP/HTTPS、流式、gzip、管理 API 以及 SNI 分流（TCP/UDP passthrough）。
- `make web-test` / `make web-typecheck`：前端 Vitest + TypeScript 检查。
