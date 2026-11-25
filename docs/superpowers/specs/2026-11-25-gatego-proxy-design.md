# gatego-proxy 第一阶段实现设计

日期：2026-11-25

## 1. Intent / Why

当前机器运行 Nginx Proxy Manager，但对实际需求（统一 HTTP 入口 + 按域名转发）来说偏重。目标是交付一个 Go 单二进制轻量反向代理，替代简单场景下的 NPM，用一个进程完成 Host 路由转发、路由管理 API 和最小 Web UI。项目尚为空白目录，只有 README 设计规格。

## 2. Goals / Non-goals / Anti-goals

**Goals**

- 单二进制，监听代理端口（默认 :80），按请求 Host 精确匹配转发到配置的上游。
- 上游支持本机端口、本机其他网卡地址、远程 host:port、远程 HTTPS。
- 独立管理端口（默认 :81），提供路由 CRUD / 启停 API 和 Lit SPA。
- 配置文件变更（watcher）或通过 API 修改后立即生效，无需重启。
- CLI 支持 start / daemon / stop / status / version，pidfile 管理。
- 完整单元测试与集成验证。

**Non-goals（第一阶段明确不做）**

- TLS 证书 / ACME、访问控制、日志统计、SQLite、复杂重写、负载均衡、健康检查、多租户。

**Anti-goals（做了反而失败）**

- 引入 nginx 或其他运行时依赖。
- 管理 API 暴露在代理端口造成路径冲突或绕过风险。
- 在请求热路径持锁做网络转发。

## 3. Constraints

- 工作目录 `/root/proj/gatego-proxy`，当前无 git 仓库，无源码。
- Go 环境变量需 `source ~/.bashrc` 加载；GOPROXY 为 goproxy.cn。
- `$HOME` 可能为空：用 `os.UserHomeDir()`，失败回退 `/root/.gatego-proxy`。
- 前端构建依赖全局 node_modules（lit、vite、happy-dom、typescript、vitest），Makefile 用软链方式接入。
- 复用 README 中已确定的纯 Go ReverseProxy 方案与 llm-gatego 工程套路。
- Web 前端严格照 `/root/proj/llm-gatego/web/README.md` 最佳实践：TS strict + `tsc --noEmit`、Lit Web Components、手写 router（pushState/popstate）、Vite 构建 + `go:embed`、Vitest + happy-dom 测 DOM/路由/构建产物、dev server `/api` 代理；服务端 SPA fallback（除 `/api` 和静态资源外返回 index.html）。
- 用户明确要求：测试完整、单元测试尽量覆盖；E2E 与单测分开；Makefile 提供独立 `make test`（单测）和 `make e2etest`（E2E）。

## 4. Approaches

| 方案 | 做法 | 取舍 | 选择 |
|---|---|---|---|
| A. 按 README 从零搭建 | 纯 Go 标准库 + Vite/Lit SPA + Makefile embed | 完全符合规格，依赖少，分层清晰；代码量最大 | **选中** |
| B. 纯 Go 后端 + 单文件 HTML 管理页 | 跳过 Vite/Lit，内嵌原生 JS 页面 | 更快交付；偏离已定前端决定，后续返工 | 不采用 |
| C. 复用 llm-gatego 骨架改造 | 找出现有仓库复用 CLI/API/Makefile | 已有代码复用；当前目录不存在该代码库，清理成本不可控 | 不采用 |

选 A 的理由：README 已经把"做什么"和"怎么组织"定得很清楚，按原计划执行风险最低；B 违背用户已做的前端决定；C 依赖不存在的前提。

## 5. 技术设计细节

### 5.1 包结构与依赖

```
cmd/gatego-proxy/       CLI 入口、daemon/pidfile、启动服务
internal/config/        配置结构、加载、保存、校验、watcher、ConfigManager
internal/router/        Host -> Route 内存索引，RWMutex
internal/proxy/         httputil.ReverseProxy 构造与转发
internal/server/        管理 API、静态资源 embed、handler 组装
internal/logger/        结构化日志（标准库 log/slog）
internal/util/          Host 归一化等纯函数
web/                    Vite + Lit SPA
internal/server/dist/   embed 产物
```

依赖方向无环：`cmd -> server -> proxy -> router -> config -> util`，`server -> config`，`proxy` 不依赖 `server`。

### 5.2 配置模型与存储

配置文件 `~/.gatego-proxy/config.json`，结构按 README 第 4 节（listen/admin/routes，Route 含 id,name,domain,target,scheme,enabled,preserveHost,createdAt,updatedAt）。

- `ConfigManager` 用 `sync.RWMutex` 保护 `current *Config`，`GetConfig()` 返回只读副本，`UpdateConfig()` 写临时文件 + rename 后替换指针。
- 配置校验：id 唯一、domain 归一化后唯一、target 非空且含 host 与端口、scheme 为 http/https。
- 域名归一化：去端口、转小写（`net.SplitHostPort` 对带端口值处理，注意 IPv6 边界按第一阶段 HTTP Host 场景处理）。

### 5.3 路由与转发

- `HostRouter` 持有 `map[string]*Route` + `RWMutex`，`Replace(routes)` 原子替换，`Lookup(host)` 返回已启用路由快照指针。
- 请求路径：读取 Host -> 归一化 -> 查路由 -> 未命中/禁用返回 404 -> 命中则获取 target/scheme/preserveHost 快照，释放锁 -> `httputil.ReverseProxy` 转发。
- `ReverseProxy` 的 Director 设置目标 scheme/host，按 preserveHost 决定是否保留原始 Host；Transport 用标准库默认（支持 HTTPS、HTTP/2、WebSocket 升级、SSE 流式）。
- 错误响应：未命中 404 JSON，上游错误 502。

### 5.4 热加载

不实现文件 watcher。配置变更只通过管理 API / Web UI：读当前配置 -> 修改副本 -> 原子写盘 -> 更新内存路由表，立即生效。

- `ConfigManager.Apply` 统一入口：Validate -> 写临时文件 + rename -> 替换内存指针 -> 通知路由表重建。
- 进程启动时从 `config.json` 加载一次；运行中不接受外部文件改动，避免两条变更路径互相覆盖。
- 校验失败保留旧配置并返回错误，不写盘、不替换。

### 5.5 管理面

- 独立 admin server，路由：`GET /api/routes`、`POST /api/routes`、`PUT /api/routes/{id}`、`DELETE /api/routes/{id}`、`POST /api/routes/{id}/enable`、`POST /api/routes/{id}/disable`、`GET /api/health`，以及 `/` 静态 SPA。
- 统一 JSON 信封 `{ok,data,error}`；错误含 code/message。
- 前端 Lit SPA 单页面 Routes：列表、新增/编辑表单、删除、启停按钮；API 调用后刷新列表。

**第一阶段前端界面功能（用户 2026-11-25 确认 OK）**

| 功能 | 行为 |
|---|---|
| 路由列表 | 表格展示 name/domain/target/scheme/enabled，每行带编辑、删除、启停按钮 |
| 新增路由 | 表单填 name/domain/target/scheme(http/https)/enabled/preserveHost，提交 `POST /api/routes` |
| 编辑路由 | 点编辑预填表单，提交 `PUT /api/routes/{id}` |
| 删除路由 | 确认后 `DELETE /api/routes/{id}` |
| 启用/禁用 | `POST /api/routes/{id}/enable` 或 `/disable` |
| 立即生效 | 每次操作成功后刷新列表，代理立即按新路由转发 |

不做：UI 组件库、复杂状态管理、多页面、美化样式（第一阶段功能优先）。
- TypeScript strict 模式，`tsc --noEmit` 类型检查；手写 router 支持 pushState/popstate；Vitest + happy-dom 测 DOM/路由/构建产物；Vite dev server 把 `/api` 代理到本地 Go 服务。
- 服务端 SPA fallback：`/api/...` 与静态资源按正常处理，其余路径返回 `index.html`。

### 5.6 CLI

- 子命令：`start -C DIR -p PORT --admin-port PORT`、`daemon ...`、`stop -C DIR`、`status -C DIR`、`version`。
- daemon 用 re-exec 脱离终端，pidfile 写配置目录；stop 读 pidfile 发 SIGTERM；status 检查进程存活。
- 版本由 Makefile ldflags 注入。

### 5.7 测试策略

- 单元测试（高覆盖）：util 归一化、config 加载/保存/校验/CRUD/原子写/Apply 失败保留旧配置、router 匹配/禁用/并发/重复域名、proxy 本机 HTTP / 远程 HTTPS / 404 / preserveHost / 上游错误、server API 全端点与错误码、daemon pidfile、CLI 参数解析。
- E2E（独立）：启动两个测试上游，配置 a.test/b.test 路由，带 Host 请求验证；API CRUD 后立即生效；CLI daemon/status/stop。E2E 放 `internal/e2e/`，文件带 `//go:build e2e`，只由 `make e2etest` 运行。
- 前端测试：Vitest + happy-dom 测 api.ts、router.ts、组件 DOM 行为、构建产物存在性；`tsc --noEmit` 类型检查。
- `make test`：Go 单元测试（排除 e2e 包）+ 前端 vitest/typecheck 由独立 target 负责；`make e2etest`：仅 E2E。两者分开，互不混入。

## 6. 实现顺序

M1 代理内核 -> M2 管理 API + 热加载 -> M3 Web UI + embed -> M4 CLI/daemon -> 全量验证与提交。

每一步完成后跑 `make test`（单元测试）与 `make e2etest`（E2E，分开）；前端构建依赖 `make web-build`。

## 7. 留给实现者的决定（我的调用）

- 日志用 `log/slog` 文本输出，不引入第三方库。
- HTTP client Transport 用 `http.DefaultTransport` 克隆，设置合理超时（如 30s）但不设整体请求超时以支持 SSE。
- 前端样式最简化，不引入组件库/状态管理。
- 测试端口用高位随机端口，避免与机器上已有服务冲突。
- API 请求体限制 1MB，防止异常输入。
- 管理 API 第一阶段不设认证（非目标），但绑定地址可通过配置限制。

## 8. 待确认

2026-11-25 用户先批准方案 A 与原始设计；随后补充三项关键要求（web 严格照 llm-gatego 最佳实践、测试完整且单测高覆盖、E2E 与单测分离并提供独立 `make test` / `make e2etest`），明确取消文件 watcher（所有配置变更只走 Web/管理 API），并确认第一阶段前端界面功能（单页面 Routes：列表/新增/编辑/删除/启停/立即生效）。上述设计已按这些要求更新，等待用户最终确认后再进入 writing-plans / 实现。
