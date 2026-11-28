# gatego-proxy HTTPS / 证书 / 管理认证 / gzip / WS-SSE / UI 重设计 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 为 gatego-proxy 增加 HTTPS + Let's Encrypt 自动签发/续签、证书管理页、管理口 Digest 登录与可选 HTTPS、路由级 Basic Auth、自定义 Host、gzip、WS/SSE 保障，并把管理 SPA 重设计为三页运维控制台。

**Architecture:** 继续沿用单二进制 + `ConfigManager.Mutate`（校验→原子写盘→替换→onChange）热更新链路。ACME 用 `golang.org/x/crypto/acme/autocert`，封装在 `internal/cert`，同时服务代理口 `:443` 与管理口可选 TLS；`internal/proxy` 加 hostHeader/Basic Auth/gzip/WS-SSE 配置；`internal/server` 加新 API 与 Digest 中间件；前端 Vite+Lit 三页 SPA，`go:embed` 嵌入。

**Tech Stack:** Go 1.27.4（`/usr/local/go/bin`）+ `golang.org/x/crypto v0.59.0`（`GOPROXY=https://goproxy.cn`）；Vite 7 + Lit 3 + TypeScript strict + Vitest + happy-dom（全局 node_modules 软链）；Makefile。

**Spec:**
- `docs/superpowers/specs/2026-11-29-tls-admin-auth-design.md`（用户 2026-11-29 确认）
- `docs/superpowers/specs/2026-11-25-gatego-proxy-design.md`（第一阶段架构基线）

## Global Constraints

- 代理默认 `:80`，HTTPS 默认 `:443`，管理默认 `:81`；配置目录默认 `os.UserHomeDir()/.gatego-proxy`，回退 `/root/.gatego-proxy`。
- 依赖方向无环：`cmd -> server -> proxy -> router -> config -> util`；新增 `internal/cert` 只被 `cmd`/`server` 引用；`proxy` 不依赖 `server`；`config` 不依赖业务层。
- 所有配置变更走 `ConfigManager.Mutate`，失败不改内存不写盘；API 统一信封 `{ok,data,error}`，请求体 1MB 上限。
- 新增配置字段必须对旧 `config.json` 零值兼容；`Config.Clone` 深拷贝所有新 slice/pointer。
- 密码只在 API 请求体中以明文 `password` 出现；落盘与 API 响应只有 `ha1`（32 位小写 hex），不回显 password。
- ACME 依赖必须固定 `golang.org/x/crypto v0.59.0`，构建需 `GOPROXY=https://goproxy.cn`（默认 proxy.golang.org 在此环境不通）。
- 管理口认证与 TLS 只作用于管理 listener；代理端口不受影响（站点级 Basic Auth 除外）。
- gzip 跳过 101 / 已有 `Content-Encoding` / 204/304 / 小于 `minBytes` 的已知长度响应；`http.Hijacker` 存在时不压缩。
- SSE 用 `FlushInterval: -1`；不设 Transport 整体 `Client.Timeout`。
- 前端界面文案统一中文；设计 token、布局、文案原则按 spec §8.2；侧栏深色唯一锚点、表格为主、动效仅一次性淡入且尊重 reduced-motion。
- 测试分 `make test`（Go 单测）/ `make e2etest`（带 `e2e` tag）/ `make web-test` / `make web-typecheck`；每任务 TDD：先写失败测试、看它失败、实现、看它通过、提交。

## Review Focus

1. **旧 config.json 没有新字段**：`Load` 后新字段为零值且服务能启动、路由照常工作 —— Task 2 `TestLoadLegacyConfig` 断言 `TLSListen == ""`、`Auth.Enabled == false`、`Routes` 正常。
2. **证书过期/续签失败时 HTTPS 不可用**：`GetCertificate` 不能 panic 或返回空证书；失败写回 `lastError`，状态变为 `error` —— Task 3 `TestGetCertificate*` 与 `TestRenewFailureRecordsError`。
3. **HTTP-01 challenge 被路由吞掉**：`/.well-known/acme-challenge/<token>` 必须先于 Host 路由匹配 —— Task 3 `TestHTTP01HandlerBeforeRouter` + Task 10 E2E。
4. **Basic Auth / Digest 凭据错误**：401 + 正确 `WWW-Authenticate`，且凭据正确时放行；禁用时完全旁路 —— Task 6 `TestBasicAuth*`、Task 8 `TestDigestMiddleware*`。
5. **gzip 不破坏 WS/SSE**：101 升级和 SSE 流不被压缩/缓冲 —— Task 6 `TestGzipSkipsUpgrade`、`TestSSEStream`。
6. **密码不落盘不回显**：设置认证密码后 config.json 与 `/api/settings`、`/api/routes`、`/api/auth/status` 响应中无明文密码 —— Task 8 `TestPasswordNeverSerialized` + Task 9 Web 测试。

---

### Task 1: 依赖固定与 Makefile GOPROXY

**Files:**
- Modify: `go.mod`
- Modify: `Makefile`

**Interfaces:**
- Produces: `go.mod` 含 `require golang.org/x/crypto v0.59.0`；Makefile 中 `test`/`test-race`/`e2etest`/`build` 命令带 `GOPROXY=https://goproxy.cn`。

- [ ] **Step 1: 获取依赖并固定版本**

Run:
```bash
export PATH=$PATH:/usr/local/go/bin
export GOPROXY=https://goproxy.cn
go get golang.org/x/crypto@v0.59.0
```
Expected: `go.mod` 增加 `require golang.org/x/crypto v0.59.0`，`go.sum` 生成；命令成功。

- [ ] **Step 2: Makefile 设置 GOPROXY**

在 `Makefile` 顶部变量区加：
```make
export GOPROXY := https://goproxy.cn
```
（`GO_PKGS` 等其他变量保持不变。）

- [ ] **Step 3: 验证现有测试仍通过**

Run: `export PATH=$PATH:/usr/local/go/bin && make test`
Expected: 全部 PASS（依赖引入不改变行为）。

- [ ] **Step 4: Commit**

```bash
git add go.mod go.sum Makefile
git commit -m "chore: pin golang.org/x/crypto for ACME support"
```

---

### Task 2: 配置模型扩展（证书/认证/TLS/gzip/路由新字段）

**Files:**
- Modify: `internal/config/types.go`
- Modify: `internal/config/validate.go`
- Modify: `internal/config/load_test.go`
- Modify: `internal/config/validate_test.go`
- Modify: `internal/config/types_test.go`

**Interfaces:**
- Consumes: 现有 `Config`、`Route`、`Clone`、`Validate`、`Load`。
- Produces: 以下类型与字段（JSON tag 按 spec §5）：

```go
type AuthConfig struct { Enabled bool; Username, Realm, HA1 string }
type ACMEConfig struct { Enabled bool; Email, DirectoryURL, Challenge, CacheDir string }
type GzipConfig struct { Enabled bool; MinBytes int }
type AdminConfig struct { Enabled bool; Listen string; TLSEnabled bool; CertificateID string }
type Certificate struct {
    ID, Name string
    Domains []string
    Provider string // "letsencrypt" | "custom"
    CertPath, KeyPath, Status string
    NotBefore, NotAfter, RenewAt int64
    LastError string
    CreatedAt, UpdatedAt int64
}
type BasicAuthConfig struct { Enabled bool; Username, Realm, HA1 string }
// Config 新增: TLSListen string; Auth AuthConfig; ACME ACMEConfig; Gzip GzipConfig; Certificates []*Certificate
// Route 新增: HostHeader, CertificateID string; BasicAuth BasicAuthConfig
func DefaultConfig() *Config // TLSListen=":443", Gzip.Enabled=true/MinBytes=1024, Auth.Realm="gatego-proxy", ACME.Enabled=true/Challenge="http-01"
func Clone(cfg *Config) *Config // 深拷贝 Certificates/Domains/BasicAuth
func Validate(cfg *Config) error // 追加校验见下
func HashHA1(username, realm, password string) string // MD5("user:realm:pass") 小写 hex
```

`Validate` 追加规则：
- `Auth.Enabled` 时 username 非空且 HA1 为 32 位 hex。
- `ACME.Challenge` 仅 `http-01`/`tls-alpn-01`（空值按 `http-01`）。
- `Certificate` ID 唯一、domains 非空且每项 `util.NormalizeHost` 非空、provider 仅 `letsencrypt`/`custom`。
- `Route.CertificateID` / `Admin.CertificateID` 非空时必须能在 `cfg.Certificates` 中找到。
- `Route.BasicAuth.Enabled` 时 username 非空且 HA1 为 32 位 hex。
- `Gzip.MinBytes >= 0`。

- [ ] **Step 1: 写失败测试**

在 `internal/config/types_test.go` 新增：
```go
func TestDefaultConfigNewFields(t *testing.T) {
    cfg := DefaultConfig()
    if cfg.TLSListen != ":443" { t.Fatalf("TLSListen = %q", cfg.TLSListen) }
    if !cfg.Gzip.Enabled || cfg.Gzip.MinBytes != 1024 { t.Fatalf("gzip = %+v", cfg.Gzip) }
    if cfg.ACME.Challenge != "http-01" || !cfg.ACME.Enabled { t.Fatalf("acme = %+v", cfg.ACME) }
}
func TestHashHA1(t *testing.T) {
    got := HashHA1("user", "realm", "pass")
    if got != "8493fbc53ba582fb4c044c456bdc40eb" { t.Fatalf("HA1 = %q", got) } // MD5(user:realm:pass)
}
func TestCloneDeepCopiesNewFields(t *testing.T) {
    cfg := DefaultConfig()
    cfg.Certificates = []*Certificate{{ID: "c1", Domains: []string{"a.test"}}}
    cfg.Routes = []*Route{{ID: "r1", BasicAuth: BasicAuthConfig{Enabled: true, Username: "u"}}}
    c := Clone(cfg)
    c.Certificates[0].Domains[0] = "b.test"
    c.Routes[0].BasicAuth.Username = "x"
    if cfg.Certificates[0].Domains[0] != "a.test" || cfg.Routes[0].BasicAuth.Username != "u" {
        t.Fatal("Clone shares nested state")
    }
}
```
（`load_test.go` 的 legacy 测试和 `validate_test.go` 的校验测试按 Global Constraints / 上方规则各写一个 `TestLoadLegacyConfig`、`TestValidateAuthAndCertRefs`。）

- [ ] **Step 2: 运行测试确认失败**

Run: `export PATH=$PATH:/usr/local/go/bin && go test ./internal/config/`
Expected: 编译失败（`AuthConfig` 等未定义、`HashHA1` 未定义）。

- [ ] **Step 3: 实现类型、默认值、Clone、Validate、HashHA1**

按 Interfaces 中的签名和规则修改 `internal/config/types.go` 与 `internal/config/validate.go`。`HashHA1` 用 `crypto/md5` + `encoding/hex`。

- [ ] **Step 4: 运行测试确认通过**

Run: `export PATH=$PATH:/usr/local/go/bin && go test ./internal/config/`
Expected: PASS。

- [ ] **Step 5: Commit**

```bash
git add internal/config/
git commit -m "feat(config): add TLS, certificates, auth and gzip config fields"
```

---

### Task 3: internal/cert 证书存储、ACME 签发/续签、手动 renew、challenge handler

**Files:**
- Create: `internal/cert/store.go`
- Create: `internal/cert/manager.go`
- Create: `internal/cert/manager_test.go`
- Create: `internal/cert/store_test.go`

**Interfaces:**
- Consumes: `config.Certificate`、`config.Config`、`config.ACMEConfig`（Task 2）。
- Produces:

```go
package cert
type Store struct { /* certs 目录 */ }
func NewStore(dir string) (*Store, error)
func (s *Store) Save(c *config.Certificate, certPEM, keyPEM []byte) error // 写 <dir>/<id>.crt/.key 0600
func (s *Store) Load(c *config.Certificate) (*tls.Certificate, error)
func (s *Store) Delete(id string) error // 删除 .crt/.key

type Manager struct { /* autocert.Manager + Store + config getter + 回调 */ }
func NewManager(cfg func() *config.Config, store *Store, onChange func(*config.Certificate)) (*Manager, error)
func NewManagerWithClient(cfg func() *config.Config, store *Store, onChange func(*config.Certificate), client *acme.Client) (*Manager, error) // 测试注入假 ACME server
func (m *Manager) HTTPHandler() http.Handler            // autocert.Manager.HTTPHandler(nil)，HTTP-01
func (m *Manager) TLSConfig() *tls.Config               // GetCertificate 按 SNI 选择：custom 用 Store.Load，ACME 用 autocert.GetCertificate；NextProtos 含 "h2","http/1.1","acme-tls/1"
func (m *Manager) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error)
func (m *Manager) Renew(ctx context.Context, id string) error // 清缓存 -> 触发 autocert 重新签发 -> 更新 Certificate 元数据 -> onChange
func (m *Manager) RunRenewLoop(ctx context.Context, interval time.Duration) // 每 6h 扫描，NotAfter 剩余 <30 天或 renewAt<=now 则续签
```

`acme/autocert` 用法：`autocert.Manager{Client: &acme.Client{DirectoryURL: ...}, Email: ..., Cache: 自定义实现（包装 Store），HostPolicy: 动态从 cfg().Certificates 收集 domains}`。为隔离测试，把 `acme.Client` 换成可注入字段（`NewManager` 接受可选 client 的变体 `NewManagerWithClient`），测试用 `httptest` 假 ACME 服务器。

- [ ] **Step 1: 写失败测试**

`internal/cert/store_test.go`：
```go
func TestStoreSaveLoadDelete(t *testing.T) {
    // 用 httptest.NewTLSServer 的证书 PEM 或 tls.X509KeyPair 自签生成
    // Save -> Load 返回非 nil tls.Certificate；Delete 后 Load 报错
    // 断言文件权限 0600
}
```
`internal/cert/manager_test.go`：
```go
func TestHTTP01HandlerBeforeRouter(t *testing.T) {
    m := newTestManager(t) // 注入假 ACME server
    rec := httptest.NewRecorder()
    m.HTTPHandler().ServeHTTP(rec, httptest.NewRequest("GET", "/.well-known/acme-challenge/token", nil))
    if rec.Code != http.StatusOK || rec.Body.String() != "token.thumbprint" { t.Fatalf(...) }
}
func TestGetCertificateCustomAndACME(t *testing.T) {
    // custom 证书通过 Store.Save，GetCertificate(hello{ServerName:"custom.test"}) 返回它
    // ACME 域名走 autocert 缓存，返回签发证书
}
func TestRenewFailureRecordsError(t *testing.T) {
    // 假 ACME server 返回 500，Renew 返回 error，Certificate.LastError 非空且 Status=="error"；onChange 被调用
}
func TestRenewLoopSkipsFreshCerts(t *testing.T) {
    // NotAfter 远未到期 + renewAt=0：不触发续签；到期前 30 天内触发
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `export PATH=$PATH:/usr/local/go/bin && go test ./internal/cert/`
Expected: 编译失败（包不存在）。

- [ ] **Step 3: 实现 Store**

按 Interfaces 实现 `internal/cert/store.go`，用 `os.WriteFile(..., 0600)` 和 `tls.X509KeyPair`。

- [ ] **Step 4: 实现 Manager**

按 Interfaces 实现 `internal/cert/manager.go`。`HostPolicy` 每次 `GetCertificate` 时从 `cfg()` 读证书域名（避免持锁）；`Renew` 用 `Delete` 缓存项后调用 `autocert.Manager.GetCertificate` 强制重签。失败时构造 `config.Certificate` 更新（Status/Error/LastError）并调用 `onChange`。

- [ ] **Step 5: 运行测试确认通过**

Run: `export PATH=$PATH:/usr/local/go/bin && go test ./internal/cert/`
Expected: PASS。

- [ ] **Step 6: Commit**

```bash
git add internal/cert/
git commit -m "feat(cert): ACME issuance, renewal loop and certificate store"
```

---

### Task 4: proxy hostHeader、Basic Auth、gzip、WS/SSE 配置

**Files:**
- Modify: `internal/proxy/handler.go`
- Modify: `internal/proxy/upstream.go`
- Create: `internal/proxy/middleware.go`
- Create: `internal/proxy/gzip.go`
- Modify: `internal/proxy/handler_test.go`
- Create: `internal/proxy/middleware_test.go`
- Create: `internal/proxy/gzip_test.go`

**Interfaces:**
- Consumes: `config.Route`、`config.GzipConfig`、`config.HashHA1`、`router.Router`（Task 2）。
- Produces:

```go
func NewHandler(r *router.Router, transport http.RoundTripper) http.Handler // 签名保持不变
func NewHandlerWithOptions(r *router.Router, transport http.RoundTripper, gzipCfg config.GzipConfig) http.Handler
func basicAuth(route *config.Route, next http.Handler) http.Handler // 401 + WWW-Authenticate: Basic realm="..."
func gzipHandler(next http.ResponseWriter, minBytes int) http.ResponseWriter // 返回包装 writer
```

`newDirector` 中 Host 优先级：`route.HostHeader != ""` → `out.Host = route.HostHeader`；否则 `route.PreserveHost == true` → 不改 `out.Host`；否则 `out.Host = route.Target`。
`ReverseProxy` 设 `FlushInterval: -1`；`NewHandlerWithOptions` 的 transport 为 nil 时用克隆的 `http.DefaultTransport`（设 `ResponseHeaderTimeout: 30s`、`IdleConnTimeout: 90s`，**不设整体超时**）。
`NewHandler` 行为等价于 `NewHandlerWithOptions(..., config.GzipConfig{})`（不压缩），保持旧测试。生产装配由 `server.ProxyHandler()` 调用 `NewHandlerWithOptions(r, nil, cfg.GetConfig().Gzip)` 启用 gzip；gzip 开关变更通过 ConfigManager onChange 重建 handler（每次请求从 ConfigManager 读当前 GzipConfig 亦可，二选一，由 server 实现时固定一种）。

- [ ] **Step 1: 写失败测试**

`internal/proxy/handler_test.go` 新增：
```go
func TestHostHeaderOverridesPreserveHost(t *testing.T) {
    // route.HostHeader="custom.example", PreserveHost=true -> 上游收到 Host: custom.example
}
func TestSSEStream(t *testing.T) {
    // 上游分 3 次 Flush 输出 "data:1\n\n" 等；客户端逐行读到 3 个事件，顺序一致
}
func TestWebSocketUpgradePassthrough(t *testing.T) {
    // 上游返回 101 + Connection: Upgrade；代理响应状态码 101，Header 透传
}
```
`internal/proxy/middleware_test.go`：
```go
func TestBasicAuthPassAndReject(t *testing.T) {
    // route.BasicAuth.Enabled=true, Username="u", HA1=HashHA1("u","r","p")
    // 正确 Basic 凭据 -> 200；错误 -> 401 且 WWW-Authenticate 含 Basic realm="r"；未启用 -> 不检查直接 200
}
```
`internal/proxy/gzip_test.go`：
```go
func TestGzipCompresses(t *testing.T) { /* Accept-Encoding: gzip + text/plain -> Content-Encoding: gzip, gzip reader 解出原文 */ }
func TestGzipSkipsUpgrade(t *testing.T) { /* 101 + Hijacker 场景不压缩 */ }
func TestGzipSkipsExistingEncoding(t *testing.T) { /* 上游已有 Content-Encoding: gzip -> 不二次压缩 */ }
func TestGzipSkipsSmallAndNoAccept(t *testing.T) { /* 无 Accept-Encoding 或小于 minBytes -> 不压缩 */ }
```

- [ ] **Step 2: 运行测试确认失败**

Run: `export PATH=$PATH:/usr/local/go/bin && go test ./internal/proxy/`
Expected: 编译失败（新函数/字段不存在）或断言失败。

- [ ] **Step 3: 实现 hostHeader + ReverseProxy 选项**

修改 `internal/proxy/upstream.go` 的 `newDirector`，修改 `internal/proxy/handler.go` 增加 `NewHandlerWithOptions` 与 `FlushInterval: -1`。

- [ ] **Step 4: 实现 Basic Auth 与 gzip**

按 Interfaces 签名创建 `internal/proxy/middleware.go` 与 `internal/proxy/gzip.go`。gzip writer 必须实现 `http.Flusher` 并显式透传；检测到 `http.Hijacker` 时不压缩。

- [ ] **Step 5: 运行测试确认通过**

Run: `export PATH=$PATH:/usr/local/go/bin && go test ./internal/proxy/`
Expected: PASS（含第一阶段全部旧测试）。

- [ ] **Step 6: Commit**

```bash
git add internal/proxy/
git commit -m "feat(proxy): host header override, basic auth, gzip, WS/SSE support"
```

---

### Task 5: server 新 API（settings / certificates / auth status）

**Files:**
- Modify: `internal/server/api.go`
- Modify: `internal/server/server.go`

**Interfaces:**
- Consumes: `config.ConfigManager`、`config.Certificate`、`config.HashHA1`、`cert.Manager`（Task 3）、`server.Server`（现有）。
- Produces: `Server` 增加字段与方法：

```go
func NewWithCert(cfg *config.ConfigManager, r *router.Router, cm *cert.Manager) *Server
func (s *Server) NewAdminHandler() http.Handler // 在 AdminHandler 基础上挂新 API + Digest 中间件
// 路由：
// GET/PUT  /api/settings
// GET      /api/certificates
// POST     /api/certificates
// GET/PUT/DELETE /api/certificates/{id}
// POST     /api/certificates/{id}/renew
// GET      /api/auth/status
```

`PUT /api/settings` 与 certificates 变更用 `s.cfg.Mutate`；密码字段 `password` 在服务端转 `HashHA1` 后写入，响应 DTO 永远只含 `ha1`。`POST /api/certificates` 创建 `pending` 证书后调用 `cm.Renew`；失败写回 `lastError` 并返回 400。`POST /api/certificates/{id}/renew` 同域名 5 分钟内重复调用返回 429。

- [ ] **Step 1: 写失败测试**

`internal/server/api_test.go` 新增：
```go
func TestSettingsPasswordHashedNotEchoed(t *testing.T) {
    // PUT /api/settings {"auth":{"enabled":true,"username":"u","password":"p","realm":"r"}}
    // 200；GET /api/settings 响应 JSON 无 "password" 子串，ha1 == config.HashHA1("u","r","p")
    // 磁盘 config.json 无明文 "p"（除其他字段巧合，断言 ha1 出现且 password key 不出现）
}
func TestCertificateCRUDAndRenew(t *testing.T) {
    // POST 创建 letsencrypt 证书（用 httptest 假 ACME，注入到 cm）-> GET 列表含它
    // POST /renew 两次，第二次 429
    // DELETE 后 GET 不含它；引用该证书的路由 PUT 校验失败 400
}
func TestAuthStatus(t *testing.T) {
    // 未开启认证时 GET /api/auth/status -> {"enabled":false,"authenticated":true}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `export PATH=$PATH:/usr/local/go/bin && go test ./internal/server/ -run 'TestSettings|TestCertificate|TestAuthStatus'`
Expected: 编译失败（`NewWithCert`/路由不存在）。

- [ ] **Step 3: 实现 API**

按 Interfaces 修改 `internal/server/api.go`；在 `server.go` 加 `NewWithCert` 与 `NewAdminHandler`，保留旧 `New`/`AdminHandler` 兼容现有测试。

- [ ] **Step 4: 运行测试确认通过**

Run: `export PATH=$PATH:/usr/local/go/bin && go test ./internal/server/`
Expected: PASS。

- [ ] **Step 5: Commit**

```bash
git add internal/server/
git commit -m "feat(api): settings, certificates and auth status endpoints"
```

---

### Task 6: server Digest 中间件与 HTTPS listener

**Files:**
- Modify: `internal/server/server.go`
- Create: `internal/server/digest.go`
- Modify: `internal/server/api_test.go`
- Modify: `internal/server/digest_test.go`

**Interfaces:**
- Consumes: `config.AuthConfig`、`cert.Manager`（Task 3）、`Server.NewAdminHandler`（Task 5）。
- Produces:

```go
func digestAuth(cfg func() *config.AuthConfig) func(http.Handler) http.Handler
// 401 + WWW-Authenticate: Digest realm="<realm>", nonce="<stable>", qop="auth", algorithm=MD5, opaque="<stable>"
// 校验 MD5(HA1:nonce:nc:cnonce:qop:MD5(method:uri))，nc 单调递增（防重放）
func (s *Server) RunWithTLS(ctx context.Context, cfg *config.ConfigManager, cm *cert.Manager, proxyAddr, tlsAddr, adminAddr string) error
// 启动 HTTP :80（含 ACME HTTP-01 handler 优先级）、HTTPS :443（cm.TLSConfig；tlsAddr== 时不启）、管理 :81（cfg.GetConfig().Admin.TLSEnabled 时用该 certificateID 的 tls.Config）；ctx 取消或任一 listener 失败则全部 graceful shutdown；代理 handler 用 cfg.GetConfig().Gzip 构造
```

- [ ] **Step 1: 写失败测试**

`internal/server/digest_test.go`：
```go
func TestDigestDisabledPassesThrough(t *testing.T) { /* Enabled=false -> 直接 200，无 WWW-Authenticate */ }
func TestDigestChallengeAndValidCredentials(t *testing.T) {
    // 无 Authorization -> 401 + WWW-Authenticate 含 Digest/realm/qop
    // 按 challenge 计算正确 Digest -> 200；错误 response -> 401
}
func TestDigestRejectsReplayedNonce(t *testing.T) { /* 相同 nc 重用 -> 401 */ }
```
`internal/server/api_test.go`：
```go
func TestRunWithTLSServesHTTPSAndAdmin(t *testing.T) {
    // 用 httptest 生成自签证书塞入 Store，cm.TLSConfig()
    // RunWithTLS(ctx, cfg, cm, "127.0.0.1:18480", "127.0.0.1:18443", "127.0.0.1:18481")；用固定高位端口 + 轮询健康检查
    // HTTPS GET 代理 Host 头 -> 200；管理口 http -> 200
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `export PATH=$PATH:/usr/local/go/bin && go test ./internal/server/ -run 'TestDigest|TestRunWithTLS'`
Expected: 编译失败。

- [ ] **Step 3: 实现 Digest 中间件**

按 Interfaces 实现 `internal/server/digest.go`；nonce/opaque 在进程启动时生成一次并复用；`nc` 用 `sync.Map` 记录每 nonce 最大值。

- [ ] **Step 4: 实现 RunWithTLS**

按 Interfaces 修改 `internal/server/server.go`；HTTP-01 challenge handler 在代理 mux 中优先匹配 `/.well-known/acme-challenge/`；保留旧 `Run` 委托给 `RunWithTLS` 的 HTTP-only 变体或独立实现。

- [ ] **Step 5: 运行测试确认通过**

Run: `export PATH=$PATH:/usr/local/go/bin && go test ./internal/server/`
Expected: PASS。

- [ ] **Step 6: Commit**

```bash
git add internal/server/
git commit -m "feat(server): digest auth middleware and HTTPS listeners"
```

---

### Task 7: cmd 装配（cert manager、TLS、续签循环、CLI 兼容）

**Files:**
- Modify: `cmd/gatego-proxy/main.go`
- Modify: `cmd/gatego-proxy/main_test.go`

**Interfaces:**
- Consumes: `cert.NewStore`、`cert.NewManager`、`Server.RunWithTLS`、`server.NewWithCert`（Tasks 3/5/6）。
- Produces: `runStart()` 内按配置构造 cert manager 并调用 `RunWithTLS`；`__daemon` 子进程参数不变；`applyOverrides` 增加 `tls-port` flag（默认 0 表示不改配置）。

- [ ] **Step 1: 写失败测试**

`cmd/gatego-proxy/main_test.go` 新增：
```go
func TestTLSFlagParsed(t *testing.T) {
    // 解析 "-p 18080 --tls-port 18443 --admin-port 18081 start"
    // 断言 tlsPort == 18443
}
func TestApplyOverridesTLSPort(t *testing.T) {
    // 设置 tlsPort=18443，applyOverrides 后 cfg.TLSListen == ":18443"
}
```
（现有 `findCommandToken` 的 `valueFlags` 需加入 `--tls-port`。）

- [ ] **Step 2: 运行测试确认失败**

Run: `export PATH=$PATH:/usr/local/go/bin && go test ./cmd/gatego-proxy/ -run 'TestTLSFlag|TestApplyOverridesTLS'`
Expected: 编译失败（`tlsPort` 未定义）。

- [ ] **Step 3: 实现 CLI 与装配**

修改 `cmd/gatego-proxy/main.go`：新增 `tlsPort int`，flag `--tls-port`；`findCommandToken` 的 `valueFlags` 加 `--tls-port`；`applyOverrides` 处理 tlsPort；`runStart` 构造 `cert.NewStore(filepath.Join(cfgDir,"certs"))`、`cert.NewManager`，启动 `RunRenewLoop(ctx, 6*time.Hour)` 后调用：
```go
srv.RunWithTLS(ctx, manager, certManager, cfg.Listen, cfg.TLSListen, cfg.Admin.Listen)
```

- [ ] **Step 4: 运行测试确认通过**

Run: `export PATH=$PATH:/usr/local/go/bin && go test ./cmd/gatego-proxy/`
Expected: PASS（含旧 CLI 测试）。

- [ ] **Step 5: Commit**

```bash
git add cmd/gatego-proxy/
git commit -m "feat(cli): wire TLS listeners and renewal loop into startup"
```

---

### Task 8: 前端基础：API 客户端、路由、布局壳与设计 token

**Files:**
- Modify: `web/src/api.ts`
- Create: `web/src/components/app-shell.ts`
- Modify: `web/src/admin.ts`
- Modify: `web/src/router.ts`
- Modify: `web/index.html`
- Modify: `web/tests/api.test.ts`
- Create: `web/tests/app-shell.test.ts`

**Interfaces:**
- Consumes: 服务端 API（Task 5/6）。
- Produces: `api.ts` 新增类型与函数：

```ts
export interface Certificate { id; name; domains: string[]; provider; certPath; keyPath; status; notBefore; notAfter; renewAt; lastError; createdAt; updatedAt }
export interface Settings { listen; tlsListen; admin: {enabled;listen;tlsEnabled;certificateID}; auth: {enabled;username;realm;ha1}; acme: {enabled;email;directoryURL;challenge;cacheDir}; gzip: {enabled;minBytes} }
export interface AuthStatus { enabled: boolean; authenticated: boolean }
export function fetchSettings(): Promise<Settings>
export function updateSettings(input: Partial<Settings> & { password?: string }): Promise<Settings>
export function fetchCertificates(): Promise<Certificate[]>
export function createCertificate(input: { name; domains; provider; email?; certPath?; keyPath? }): Promise<Certificate>
export function renewCertificate(id: string): Promise<Certificate>
export function deleteCertificate(id: string): Promise<Certificate>
export function fetchAuthStatus(): Promise<AuthStatus>
```
`app-shell.ts` 导出 `AppShell extends LitElement`：深色侧栏 + 顶部状态条 + `<slot>` 内容区；语言中文；CSS token 按 spec §8.2（`--ink/#0E1B1A`、`--panel/#F7F8F5`、`--signal/#0B7A6E`、`--alert/#B23A2B`、`--line/#C9D2CE`、`--muted/#5A6B66`），响应式折叠，一次性淡入 + `prefers-reduced-motion`。
`router.ts` 新增 `currentPage(): 'routes'|'certificates'|'settings'`。`admin.ts` 注册 `<gp-app-shell>` 并根据路由渲染对应页面元素。

- [ ] **Step 1: 写失败前端测试**

`web/tests/api.test.ts` 新增：断言 `fetchSettings`/`fetchCertificates`/`createCertificate`/`renewCertificate`/`deleteCertificate`/`fetchAuthStatus` 调用正确路径与信封解包。
`web/tests/app-shell.test.ts`：
```ts
it('renders nav and status bar in Chinese', async () => { /* mount gp-app-shell，断言 shadowRoot 文本含 '站点'、'证书'、'设置'，含状态条 */ })
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd web && NODE_PATH=$(npm root -g) npx vitest run`
Expected: FAIL（类型/组件不存在）。

- [ ] **Step 3: 实现 api.ts 与 app-shell.ts**

按 Interfaces 实现；`api.ts` 的 401 错误处理给出中文提示"管理口已启用登录，请输入用户名和密码"。

- [ ] **Step 4: 实现路由壳与 index.html**

修改 `router.ts`、`admin.ts`、`web/index.html`（`<gp-app-shell>` 替代 `<gp-routes>`，`lang="zh-CN"`）。

- [ ] **Step 5: 运行测试与类型检查确认通过**

Run: `cd web && NODE_PATH=$(npm root -g) npx vitest run && npx tsc --noEmit`
Expected: PASS。

- [ ] **Step 6: Commit**

```bash
git add web/
git commit -m "feat(web): API client, app shell and route navigation"
```

---

### Task 9: 前端三页：Routes / Certificates / Settings

**Files:**
- Modify: `web/src/components/routes-page.ts`
- Create: `web/src/components/certificates-page.ts`
- Create: `web/src/components/settings-page.ts`
- Modify: `web/tests/routes-page.test.ts`
- Create: `web/tests/certificates-page.test.ts`
- Create: `web/tests/settings-page.test.ts`

**Interfaces:**
- Consumes: Task 8 的 api.ts 函数与 AppShell 布局；Task 2 的字段语义。
- Produces: `<gp-routes>` 扩展字段，新增 `<gp-certificates>`、`<gp-settings>`；三页都使用同一套 shell 样式变量。

Routes 页表单分组：基础（name/domain）、转发（target/scheme/hostHeader/preserveHost）、TLS（certificateID 下拉）、访问控制（basicAuth.enabled/username/password）；表格列：名称/域名/上游/证书/状态/操作。
Certificates 页：表格（域名/状态/到期时间/剩余天数/操作：续签、删除）+ 新建表单（provider/domains/email/custom cert+key）；剩余 <30 天用 `--alert`。
Settings 页：监听（HTTP/HTTPS/管理口）、ACME、管理口安全（HTTPS+证书、Digest+用户名/密码/realm、gzip+minBytes），保存后状态条显示"已保存"。

- [ ] **Step 1: 写失败前端测试**

每个页面一个测试文件，断言：
```ts
// routes-page: 表单含 hostHeader 输入、证书下拉、Basic Auth 开关；提交时 PUT/POST body 含新字段
// certificates-page: 列表渲染剩余天数；点击"立即续签"调用 /api/certificates/{id}/renew；删除调用 DELETE
// settings-page: 开启认证并提交时 body 含 password 字段；响应不回显 password；保存后显示"已保存"
```

- [ ] **Step 2: 运行测试确认失败**

Run: `cd web && NODE_PATH=$(npm root -g) npx vitest run`
Expected: FAIL。

- [ ] **Step 3: 实现三页组件**

按 Interfaces 和 spec §8.3 实现；所有用户可见文案中文；按钮用 spec 文案（"保存修改"/"立即续签"/"新增站点"）。

- [ ] **Step 4: 运行测试、类型检查与构建确认通过**

Run:
```bash
cd web && NODE_PATH=$(npm root -g) npx vitest run && npx tsc --noEmit && npx vite build
```
Expected: PASS，`web/dist` 产出 hashed asset。

- [ ] **Step 5: Commit**

```bash
git add web/
git commit -m "feat(web): routes, certificates and settings pages"
```

---

### Task 10: E2E、文档更新与最终验证

**Files:**
- Modify: `internal/e2e/integration_test.go`
- Modify: `README.md`
- Modify: `docs/architecture.md`
- Modify: `Makefile`（若需 e2e 带 GOPROXY）

**Interfaces:**
- Consumes: 全部前序任务。
- Produces: E2E 覆盖 HTTP+HTTPS 双端口、ACME challenge 优先、证书 API 热更新、WS/SSE/gzip、Digest 管理口。

- [ ] **Step 1: 写 E2E 测试**

在 `internal/e2e/integration_test.go` 新增 `TestHTTPSAndFeatures`：
```go
// 启动自签 HTTPS listener（用 cert.Store 注册 custom 证书）
// 断言：HTTPS Host 路由转发成功；HTTP-01 challenge 路径返回 token 而非 404；
//       gzip Accept-Encoding 返回 gzip；SSE 多事件顺序；WS 101；
//       PUT settings 开 Digest 后管理 API 无凭据 401， Digest 凭据正确 200；
//       POST /api/certificates/renew 后 HTTPS 仍可访问且不重启
```

- [ ] **Step 2: 运行 E2E 确认失败**

Run: `export PATH=$PATH:/usr/local/go/bin && make e2etest`
Expected: FAIL（新断言未满足或编译失败）。

- [ ] **Step 3: 修复集成问题并更新文档**

按需修复组装层；更新 `README.md`（去掉"暂不做 TLS"、补充 HTTPS/证书/认证/gzip/WS/SSE/自定义 Host 的使用说明与配置示例）与 `docs/architecture.md`（新包 `internal/cert`、双/三端口、TLS 与续签流程、Digest 与管理口 HTTPS）。

- [ ] **Step 4: 全量验证**

Run:
```bash
export PATH=$PATH:/usr/local/go/bin
make test && make test-race && make e2etest && make web-test && make web-typecheck && make build
```
Expected: 全部 PASS；`dist/gatego-proxy` 生成。

- [ ] **Step 5: Commit**

```bash
git add internal/e2e/ README.md docs/architecture.md Makefile
git commit -m "test: e2e coverage for TLS, auth and streaming; update docs"
```
