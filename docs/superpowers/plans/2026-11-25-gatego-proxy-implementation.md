# gatego-proxy 第一阶段 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 交付 Go 单二进制轻量反向代理：按 Host 精确转发到本机/远程 HTTP(S) 上游，提供独立管理端口的 CRUD API 与最小 Lit SPA，所有配置变更只走 Web/API 并立即生效，支持 CLI/daemon。

**Architecture:** 纯 Go 标准库 `net/http/httputil.ReverseProxy` 作数据面，`internal/{config,router,proxy,server}` 分层无环；配置以 `sync.RWMutex` + 指针快照管理，API 共用 `ConfigManager.Apply`（校验 → 原子写盘 → 替换指针 → 更新路由表）；Vite + Lit SPA 构建后 `//go:embed` 嵌入二进制。无文件 watcher。

**Tech Stack:** Go 1.27.4（`/usr/local/go/bin`，需显式 export PATH），标准库仅；Vite + Lit + TypeScript strict + Vitest + happy-dom（全局 node_modules 软链）；Makefile。

**Spec:**
- `docs/superpowers/specs/2026-11-25-gatego-proxy-design.md`（用户 2026-11-25 确认）
- `README.md`（原始规格）

## Global Constraints

- 代理默认 `:80`，管理默认 `:81`；配置目录默认 `~/.gatego-proxy`，回退 `/root/.gatego-proxy`。
- 依赖方向：`cmd -> server -> proxy -> router -> config -> util`，`server -> config`；`proxy` 不依赖 `server`，`config` 不依赖业务层。
- 请求热路径只读路由快照、释放锁后再转发；禁止持锁做网络 I/O。
- **不实现文件 watcher**：启动加载一次 config.json；运行中只通过 Web/API 变更。`Apply` = Validate -> Save(临时文件+rename) -> 替换指针 -> onChange，校验失败保留旧配置。
- 域名匹配：去端口、转小写、精确匹配；禁用/未命中返回 404。
- 管理 API 统一信封 `{ok,data,error}`；请求体上限 1MB；第一阶段无认证。
- Web 严格照 `/root/proj/llm-gatego/web/README.md`：TS strict + `tsc --noEmit`、Lit Web Components、手写 router（pushState/popstate）、Vite 构建 + go:embed、Vitest + happy-dom 测 DOM/路由/构建产物、dev server `/api` 代理、服务端 SPA fallback。
- 单页面 Routes 功能（已确认）：列表 / 新增 / 编辑 / 删除 / 启停 / 立即生效；不做 UI 组件库、复杂状态管理、多页面、美化样式。
- 测试完整且单测高覆盖；E2E 放 `internal/e2e/` 带 `//go:build e2e`，`make test` 与 `make e2etest` 分离。
- 不引入 nginx、SQLite、第三方 Go 依赖。
- 项目已 `git init`（master 分支），Task 1 会做首次提交。

## Review Focus

1. **Host 带端口/大小写/空 Host** 必须归一化后精确匹配，空 Host 应 404 而非 panic。测：`internal/util/host_test.go` + `internal/router/router_test.go`。
2. **路由禁用与重复域名** 禁用路由不得命中；配置校验拒绝归一化后重复域名。测：`internal/router/router_test.go` + `internal/config/validate_test.go`。
3. **Apply 失败不得破坏运行中配置** 非法 target/scheme 时旧配置保留、不写盘。测：`internal/config/manager_test.go`。
4. **API 变更立即生效且持久化** POST 后不重启即可通过 Host 转发；重启后从文件恢复。测：`internal/server/api_test.go`（单测）+ `internal/e2e/integration_test.go`（E2E）。
5. **HTTPS 上游与 preserveHost** scheme=https 走 TLS；preserveHost=true 上游收到原始 Host，false 收到 target host。测：`internal/proxy/handler_test.go` 用 `httptest.NewTLSServer`。
6. **SPA fallback 不吞 API/静态资源** `/api/*` 与 `/assets/*` 必须走 API/文件，其他路径返回 index.html。测：`internal/server/static_test.go` + `web/tests/build.test.ts`。

---

### Task 1: 项目骨架、Makefile 与首次提交

**Files:**
- Create: `Makefile`, `.gitignore`, `docs/architecture.md`
- Modify: `go.mod`（已存在）

**Interfaces:**
- Produces: Makefile targets `build`, `test`, `e2etest`, `web-deps`, `web-dev`, `web-build`, `web-test`, `web-typecheck`, `clean`；`main.version` 由 ldflags 注入。

- [ ] **Step 1: 写 Makefile**

按 README 第 11 节并扩展：`web-deps`（软链全局 lit/vite/typescript/vitest/happy-dom）、`web-dev`（vite + `/api` 代理）、`web-build`（输出 web/dist -> internal/server/dist）、`web-test`（vitest run）、`web-typecheck`（tsc --noEmit）、`test`（`go test $(go list ./... | grep -v /internal/e2e)`）、`e2etest`（`go test -tags=e2e ./internal/e2e/`）、`test-race`、`build`、`clean`。VERSION 用 `git describe --tags --always --dirty` 回退 `dev`；LDFLAGS 注入 `main.version`。

- [ ] **Step 2: 写 .gitignore 与 docs/architecture.md**

`.gitignore` 忽略 `dist/`、`internal/server/dist/`、`web/dist/`、`web/node_modules/`、`*.pid`、`.superpowers/`。`docs/architecture.md` 写包依赖图、双端口、API 驱动的热更新流程，指向设计文档。

- [ ] **Step 3: 首次提交**

Run: `export PATH=$PATH:/usr/local/go/bin && git add . && git commit -m "chore: scaffold gatego-proxy project"`
Expected: 提交成功（此提交是所有后续任务的 BASE）。

---

### Task 2: util 包 Host 归一化

**Files:**
- Create: `internal/util/host.go`, `internal/util/host_test.go`

**Interfaces:**
- Produces: `func NormalizeHost(raw string) string`（去端口、去空白、转小写；IPv6 带端口按 `net.SplitHostPort`；失败返回小写去空白原值）。

- [ ] **Step 1: 写失败测试**

表驱动：`"EXAMPLE.com:8080" -> "example.com"`, `" demo.local " -> "demo.local"`, `"[::1]:80" -> "::1"`, `"" -> ""`, `"no-port.example" -> "no-port.example"`, `"a:b:c" -> "a:b:c"`（非法端口不误切）。

- [ ] **Step 2: 验证 RED**

Run: `export PATH=$PATH:/usr/local/go/bin && go test ./internal/util/`
Expected: FAIL，`NormalizeHost` 未定义。

- [ ] **Step 3: 实现 `NormalizeHost`**

`TrimSpace`+`ToLower`；先 `net.SplitHostPort` 成功取 host；失败时仅当单个冒号且后缀全数字才切掉；裸 IPv6 保留。

- [ ] **Step 4: 验证 GREEN 并提交**

Run: `export PATH=$PATH:/usr/local/go/bin && go test ./internal/util/ && git add internal/util && git commit -m "feat: add host normalization"`
Expected: PASS。

---

### Task 3: config 类型、加载、保存与校验

**Files:**
- Create: `internal/config/types.go`, `internal/config/load.go`, `internal/config/save.go`, `internal/config/validate.go`, `internal/config/types_test.go`, `internal/config/load_test.go`, `internal/config/save_test.go`, `internal/config/validate_test.go`

**Interfaces:**
- Consumes: `util.NormalizeHost`
- Produces:
  - `type Route struct { ID, Name, Domain, Target, Scheme string; Enabled, PreserveHost bool; CreatedAt, UpdatedAt int64 }`
  - `type AdminConfig struct { Enabled bool; Listen string }`
  - `type Config struct { Listen string; Admin AdminConfig; Routes []*Route }`
  - `func DefaultConfig() *Config`
  - `func Load(path string) (*Config, error)`
  - `func Save(path string, cfg *Config) error`
  - `func Validate(cfg *Config) error`
  - `func Clone(cfg *Config) *Config`
  - `func DefaultDir() string`（`os.UserHomeDir()` 失败回退 `/root/.gatego-proxy`）

- [ ] **Step 1: 写失败测试**

`types_test.go`: DefaultConfig 的 listen `:80`、admin `:81`、routes 空；DefaultDir 非空。
`load_test.go`: 写 README 示例 JSON -> Load 字段一致；文件不存在 -> error；非法 JSON -> error。
`save_test.go`: Save 后 Load 内容一致；Clone 深拷贝（改副本 route 不影响原）。
`validate_test.go`: (a) `"A.local:80"` 与 `"a.local"` 重复 -> error；(b) scheme 非 http/https -> error；(c) target 为空/无端口 -> error；(d) 正常 -> nil；(e) id 重复 -> error。

- [ ] **Step 2: 验证 RED**

Run: `export PATH=$PATH:/usr/local/go/bin && go test ./internal/config/`
Expected: FAIL，符号未定义。

- [ ] **Step 3: 实现**

按 README 字段；`Save` 用 `os.CreateTemp` 同目录 + `os.Rename`；JSON `MarshalIndent` 2 空格；Validate 用 `util.NormalizeHost` + `net.SplitHostPort`。

- [ ] **Step 4: 验证 GREEN 并提交**

Run: `export PATH=$PATH:/usr/local/go/bin && go test ./internal/config/ && git add internal/config && git commit -m "feat: add config types load save validate"`
Expected: PASS。

---

### Task 4: ConfigManager（无 watcher）

**Files:**
- Create: `internal/config/manager.go`, `internal/config/manager_test.go`

**Interfaces:**
- Consumes: `Load`, `Save`, `Clone`, `Validate`, `DefaultDir`
- Produces:
  - `type ConfigManager struct{ ... }`
  - `func NewManager(path string, onChange func(*Config)) (*ConfigManager, error)`（加载文件，不存在则写 DefaultConfig）
  - `func (m *ConfigManager) GetConfig() *Config`
  - `func (m *ConfigManager) Apply(cfg *Config) error`（Validate -> Save -> 替换 current -> onChange）
  - `func (m *ConfigManager) Mutate(fn func(*Config) error) error`（Clone -> fn -> Apply）
  - `func (m *ConfigManager) Path() string`

- [ ] **Step 1: 写失败测试**

`manager_test.go`: (a) NewManager 临时目录创建默认配置；(b) Mutate 新增 route 后文件持久化且 GetConfig 可见；(c) Apply 非法配置返回 error，GetConfig 与文件内容均保持旧值，onChange 不触发；(d) 并发 Mutate/GetConfig 无 race；(e) onChange 收到与文件一致的新配置。

- [ ] **Step 2: 验证 RED**

Run: `export PATH=$PATH:/usr/local/go/bin && go test ./internal/config/`
Expected: FAIL，符号未定义。

- [ ] **Step 3: 实现 ConfigManager**

`sync.RWMutex` 保护 `current *Config`；`GetConfig` 返回 Clone；`Apply` 先 Validate 再 Save，成功后写 current 并调 onChange；任何错误前不修改内存。

- [ ] **Step 4: 验证 GREEN 并提交**

Run: `export PATH=$PATH:/usr/local/go/bin && go test -race ./internal/config/ && git add internal/config && git commit -m "feat: add config manager (API-driven, no watcher)"`
Expected: PASS。

---

### Task 5: router 包 Host 路由索引

**Files:**
- Create: `internal/router/router.go`, `internal/router/router_test.go`

**Interfaces:**
- Consumes: `config.Route`, `util.NormalizeHost`
- Produces:
  - `type Router struct{ ... }`
  - `func New() *Router`
  - `func (r *Router) Replace(routes []*config.Route)`
  - `func (r *Router) Lookup(rawHost string) (*config.Route, bool)`

- [ ] **Step 1: 写失败测试**

(a) `"A.Test:8080"` 命中 `a.test` 启用路由；(b) disabled 不命中；(c) Replace 后旧路由失效；(d) 100 并发 Replace/Lookup 无 race；(e) 空 Host 不命中；(f) `Replace` 只索引 enabled=true。

- [ ] **Step 2: 验证 RED**

Run: `export PATH=$PATH:/usr/local/go/bin && go test ./internal/router/`
Expected: FAIL。

- [ ] **Step 3: 实现**

`map[string]*config.Route`+`RWMutex`；Replace 构造新 map 一次赋值；Lookup 归一化后 RLock 读取返回指针快照。

- [ ] **Step 4: 验证 GREEN 并提交**

Run: `export PATH=$PATH:/usr/local/go/bin && go test -race ./internal/router/ && git add internal/router && git commit -m "feat: add host router"`
Expected: PASS。

---

### Task 6: proxy 包 ReverseProxy 转发

**Files:**
- Create: `internal/proxy/handler.go`, `internal/proxy/upstream.go`, `internal/proxy/handler_test.go`

**Interfaces:**
- Consumes: `config.Route`, `router.Router`
- Produces:
  - `func NewHandler(r *router.Router, transport http.RoundTripper) http.Handler`
  - 未命中/空 Host -> JSON 404 `{"ok":false,"error":{"code":"ROUTE_NOT_FOUND","message":"route not found"}}`
  - 上游错误 -> 502

- [ ] **Step 1: 写失败测试**

(a) HTTP 上游回显 path/query；(b) HTTPS 上游（`httptest.NewTLSServer` + 测试 transport）；(c) 未命中 -> 404 + code；(d) preserveHost=true 上游收到原始 Host，false 收到 target host；(e) 上游关闭 -> 502；(f) 禁用路由 -> 404；(g) Host 带端口归一化命中。

- [ ] **Step 2: 验证 RED**

Run: `export PATH=$PATH:/usr/local/go/bin && go test ./internal/proxy/`
Expected: FAIL。

- [ ] **Step 3: 实现**

`httputil.ReverseProxy` + Director：设 `out.URL.Scheme=route.Scheme`、`out.URL.Host=route.Target`、`out.Host` 按 preserveHost；transport 为 nil 用 `http.DefaultTransport`；ErrorHandler 写 502 JSON。

- [ ] **Step 4: 验证 GREEN 并提交**

Run: `export PATH=$PATH:/usr/local/go/bin && go test -race ./internal/proxy/ && git add internal/proxy && git commit -m "feat: add reverse proxy handler"`
Expected: PASS。

---

### Task 7: 管理 API 与 server 装配

**Files:**
- Create: `internal/server/server.go`, `internal/server/api.go`, `internal/server/api_test.go`

**Interfaces:**
- Consumes: `config.ConfigManager`, `router.Router`
- Produces:
  - `type Server struct{ ... }`
  - `func New(cfg *config.ConfigManager, r *router.Router) *Server`
  - `func (s *Server) RoutesHandler() http.Handler`
  - `func (s *Server) ProxyHandler() http.Handler`
  - `func (s *Server) Run(ctx context.Context, proxyAddr, adminAddr string) error`
  - `type Envelope struct{ OK bool; Data any; Error *APIError }` + `APIError{Code, Message string}`

- [ ] **Step 1: 写失败测试**

`api_test.go` 用 httptest：(a) `GET /api/health` -> ok:true；(b) `POST /api/routes` 合法 -> 200 且 manager/router 可见；(c) 重复域名 -> 400 + `DUPLICATE_DOMAIN`；(d) GET/PUT/DELETE 与 enable/disable 全部端点；(e) 不存在 id -> 404 `ROUTE_NOT_FOUND`；(f) 超大 body -> 413；(g) 非法 JSON -> 400；(h) 禁用后 proxy handler 立即 404。

- [ ] **Step 2: 验证 RED**

Run: `export PATH=$PATH:/usr/local/go/bin && go test ./internal/server/`
Expected: FAIL。

- [ ] **Step 3: 实现 server/api**

Go 1.27 `http.ServeMux` method+path pattern 或手写解析；每个变更调 `manager.Mutate`，成功后 `router.Replace(manager.GetConfig().Routes)`（在 onChange 中统一做，见 Task 4）；`http.MaxBytesReader` 限 1MB；错误码统一；`Run` 起两个 http.Server + signal 优雅关闭。manager 的 onChange 在 New() 时由组装层注入（`func(c *config.Config){ r.Replace(c.Routes) }`）。

- [ ] **Step 4: 验证 GREEN 并提交**

Run: `export PATH=$PATH:/usr/local/go/bin && go test -race ./internal/server/ && git add internal/server && git commit -m "feat: add admin API and server assembly"`
Expected: PASS。

---

### Task 8: E2E 测试（独立）

**Files:**
- Create: `internal/e2e/integration_test.go`（首行 `//go:build e2e`）

**Interfaces:**
- Consumes: Task 1-7 全部导出接口；仅由 `make e2etest` 运行。

- [ ] **Step 1: 写测试**

启动两个 httptest 上游返回 service-a/b；临时目录 manager + router（onChange 接 router.Replace）；用 httptest.NewServer 包代理 handler 和管理 handler：
(a) `Host: a.test` -> service-a，`b.test` -> service-b，未知 -> 404；
(b) API POST 新增 `c.test` 后 `Host: c.test` 立即返回新上游；
(c) API disable `a.test` 后该 Host 返回 404；
(d) 重启 manager（NewManager 同路径）后路由仍在。

- [ ] **Step 2: 运行**

Run: `export PATH=$PATH:/usr/local/go/bin && make e2etest`
Expected: PASS（首次可能装配顺序问题，修正后 PASS）。

- [ ] **Step 3: 提交**

Run: `git add internal/e2e && git commit -m "test: add e2e proxy and hot reload tests"`
Expected: PASS。

---

### Task 9: Web UI 与 embed（严格照 llm-gatego web README）

**Files:**
- Create: `web/package.json`, `web/index.html`, `web/vite.config.ts`, `web/tsconfig.json`, `web/vitest.config.mjs`, `web/tests/setup.ts`, `web/tests/api.test.ts`, `web/tests/router.test.ts`, `web/tests/routes-page.test.ts`, `web/tests/build.test.ts`, `web/src/api.ts`, `web/src/router.ts`, `web/src/admin.ts`, `web/src/components/routes-page.ts`, `internal/server/static.go`, `internal/server/static_test.go`, `internal/server/dist/.gitkeep`
- Modify: `internal/server/server.go`（admin mux 挂 `/` 静态 SPA + fallback）

**Interfaces:**
- Consumes: API 契约（Task 7）
- Produces: `//go:embed all:dist` 嵌入；单页面 Routes 列表/新增/编辑/删除/启停/立即生效；手写 router；SPA fallback。

- [ ] **Step 1: 建工程配置与失败测试**

`package.json` 依赖 lit 3.3.3，devDependencies vite 7.3.8 / happy-dom 21.0.4 / typescript 7.0.2 / vitest 5.0.5，scripts: dev/build/test/typecheck。
`vite.config.ts`: appType spa, outDir dist, assetsDir assets, hash 文件名（Vite 默认），server.proxy `/api` -> `http://localhost:4000`。
`tsconfig.json`: strict, moduleResolution bundler, noEmit, types []。
`vitest.config.mjs`: environment happy-dom, globals true, setupFiles setup.ts。
写测试：`api.test.ts`（mock fetch 验证信封解析、POST body）、`router.test.ts`（navigate/pushState/popstate/subscribe）、`routes-page.test.ts`（组件渲染列表、点击启停/删除触发正确 API）、`build.test.ts`（检查 dist/index.html 与 assets 存在，hash 文件名）。

- [ ] **Step 2: 验证 RED**

Run: `cd web && NODE_PATH=$(npm root -g) npx vitest run`
Expected: FAIL，源文件未实现。

- [ ] **Step 3: 实现前端源码**

`api.ts`: `api<T>`/`post<T>` 封装信封 + 错误处理，`fetchRoutes`/`createRoute`/`updateRoute`/`deleteRoute`/`setRouteEnabled`。
`router.ts`: 按 llm-gatego 模式（currentPath/navigate/subscribe/startRouter/stopRouter，文档 click 委托含 composedPath 处理 shadow DOM）。
`components/routes-page.ts`: Lit `@customElement('gp-routes')`，render 表格 + 表单，state routes/editing/error；connectedCallback 加载列表；事件触发 API 后刷新。
`admin.ts`: 注册组件 + startRouter + bootstrap。

- [ ] **Step 4: 验证 GREEN**

Run: `cd web && NODE_PATH=$(npm root -g) npx vitest run && NODE_PATH=$(npm root -g) npx tsc --noEmit && NODE_PATH=$(npm root -g) vite build`
Expected: PASS，web/dist/index.html 与 assets 生成。

- [ ] **Step 5: embed 与 SPA fallback**

`static.go`: `//go:embed all:dist` -> `distFS`；`staticHandler()` 用 `http.FileServer` + 自定义 fallback：`/api/` 交给 API mux（不进 static），静态文件存在直接服务，其他返回 index.html。写 `static_test.go` 覆盖 fallback / assets / api 不吞。
在 `server.go` admin mux 挂 `/` -> staticHandler。

- [ ] **Step 6: Go 单测与提交**

Run: `make web-build && export PATH=$PATH:/usr/local/go/bin && make test`
Expected: PASS，embed 编译成功。

Run: `git add web internal/server && git commit -m "feat: add Lit SPA and embed static assets"`
Expected: PASS。

---

### Task 10: CLI 与 daemon

**Files:**
- Create: `cmd/gatego-proxy/main.go`, `cmd/gatego-proxy/main_test.go`, `internal/daemon/pid.go`, `internal/daemon/pid_test.go`, `internal/logger/logger.go`

**Interfaces:**
- Produces: `main.version`；CLI `start/daemon/stop/status/version`；`daemon` 包 `WritePID`/`ReadPID`/`IsRunning`/`RemovePID`；`logger.New(level) *slog.Logger`。

- [ ] **Step 1: 写失败测试**

`pid_test.go`: 写/读/删往返；IsRunning 当前进程 true、不存在 false。
`main_test.go`: flag 默认值 `-C` = config.DefaultDir()、`-p` = 80、`--admin-port` = 81；version 输出含 main.version。

- [ ] **Step 2: 验证 RED**

Run: `export PATH=$PATH:/usr/local/go/bin && go test ./cmd/... ./internal/daemon/`
Expected: FAIL。

- [ ] **Step 3: 实现 daemon/logger**

pidfile `gatego-proxy.pid`；IsRunning 用 `syscall.Kill(pid,0)`；logger 用 `slog.NewTextHandler` 写 stderr。

- [ ] **Step 4: 实现 CLI main**

`start`: 加载 config（应用 -p/--admin-port 覆盖）、NewManager(onChange -> router.Replace)、New Router、初始 Replace、New Server、Run。
`daemon`: re-exec 当前二进制 + 内部 `__daemon` flag + Setsid，父进程写 pidfile 退出。
`stop`: ReadPID -> SIGTERM -> 等待 -> RemovePID。
`status`: running/stopped + pid。
`version`: 打印 main.version。

- [ ] **Step 5: 验证与提交**

Run: `make web-build && export PATH=$PATH:/usr/local/go/bin && make test && make e2etest && make build && ./dist/gatego-proxy version`
Expected: PASS，版本非空，二进制生成。

Run: `git add cmd internal/daemon internal/logger && git commit -m "feat: add CLI and daemon support"`
Expected: PASS。

---

### Task 11: 最终验证与收尾

**Files:**
- Modify: `README.md`（如有实测偏差）、`docs/architecture.md`

- [ ] **Step 1: 全量验证**

Run: `make web-build && export PATH=$PATH:/usr/local/go/bin && make test && make web-test && make web-typecheck && make e2etest`
Expected: 全部 PASS。

- [ ] **Step 2: 手工冒烟**

```bash
export PATH=$PATH:/usr/local/go/bin
make build
TMPDIR=$(mktemp -d)
./dist/gatego-proxy start -C "$TMPDIR" -p 18080 --admin-port 18081 &
sleep 1
curl -sS http://127.0.0.1:18081/api/health
curl -sS -X POST http://127.0.0.1:18081/api/routes -H 'Content-Type: application/json' \
  -d '{"name":"demo","domain":"demo.local","target":"127.0.0.1:3000","scheme":"http","enabled":true,"preserveHost":false}'
curl -sS -o /dev/null -w '%{http_code}\n' -H 'Host: demo.local' http://127.0.0.1:18080/
```
Expected: health ok:true；POST 成功；代理请求非 404。

- [ ] **Step 3: 最终提交**

Run: `git add -A && git commit -m "chore: finalize gatego-proxy phase one"`
Expected: `git status --short` 干净（忽略文件除外）。
