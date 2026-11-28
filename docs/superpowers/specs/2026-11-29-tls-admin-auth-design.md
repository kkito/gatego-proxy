# gatego-proxy 第二阶段设计：HTTPS / ACME、gzip、WS/SSE、证书与管理认证

日期：2026-11-29

## 1. Intent / Why

第一阶段已交付单二进制反向代理（Host 路由 + CRUD API + Lit SPA + CLI/daemon）。用户希望它进一步对标 Nginx Proxy Manager 的常用能力：

- 站点可启用 HTTPS，证书由 Let's Encrypt 自动签发并到期自动续签；证书有独立管理页面，支持重新签发。
- 反代支持 gzip、WebSocket、SSE。
- 路由支持自定义转发 Host 头（不依赖 preserveHost 的二选一）。
- 管理界面完整：Routes / Certificates / Settings 三个页面。
- 管理口可登录：开关、用户名、Digest 密码（HA1）均存 `config.json`。
- 管理口（81）同样可启用 HTTPS，复用同一套证书机制。
- 单个站点（路由）可开启 Basic Auth。

## 2. Goals / Non-goals / Anti-goals

**Goals**

- 每条路由可选择证书；未选证书的路由继续走 HTTP。
- 证书管理页：ACME 证书创建（域名列表）、状态/到期时间展示、删除、手动立即续签（重新签发）。
- ACME 自动续签：后台定期检查，到期前自动续签并热替换 TLS 证书，无需重启。
- HTTP-01 与 TLS-ALPN-01 挑战均支持（80/443 可 bind）；挑战优先于路由转发。
- gzip：按客户端 `Accept-Encoding: gzip` 对可压缩响应流式压缩；跳过 101 与已编码响应。
- WS/SSE：保持透传；SSE 禁用响应缓冲；提供可配置的读/空闲超时与显式测试。
- 路由新增 `hostHeader`：显式指定转发请求的 Host，优先级高于 `preserveHost`。
- 管理口 Digest 认证可开关；凭据存配置（用户名 + HA1，不明文）；未开启时行为不变。
- 管理口 HTTPS 可开关，使用配置中选定的证书（与站点证书共用一套存储/ACME 签发/续签）；开启后 81 端口为 HTTPS，HTTP 可关闭或保留跳转。
- 路由级 Basic Auth：按站点配置用户名 + HA1，对代理流量做认证（与 `Authorization` 头透传行为明确）。
- 全部配置经现有 `ConfigManager.Mutate`（校验 → 原子写盘 → 替换 → onChange），立即生效。

**Non-goals**

- 不引入 nginx / certbot 等外部进程；仍是单二进制。
- 不做通配符域名、路径路由、负载均衡、健康检查、访问日志统计、多租户。
- 不做 SQLite；仍用 JSON 文件。
- 不实现 ACME DNS-01。
- 不实现证书吊销（revoke）；"删除"仅移除本机证书与配置引用。
- 不改第一阶段 CLI 兼容行为（start/daemon/stop/status/version）。

**Anti-goals**

- 管理 API 暴露在代理端口。
- 在请求热路径持锁做网络 I/O 或读取证书文件。
- 把明文密码写入 `config.json`。
- 对 `101 Switching Protocols`、SSE 或已有 `Content-Encoding` 的响应做 gzip。

## 3. Constraints

- Go 1.27.4；Go 工具链在 `/usr/local/go/bin`，Makefile 目标需 PATH 可用。
- `GOPROXY=https://goproxy.cn` 可拉取 `golang.org/x/crypto`（已验证：`v0.59.0`，含 `acme/autocert`）；Makefile/实施需设置该 GOPROXY 或 `go mod` 固定版本后 vendor，避免依赖默认 proxy.golang.org 失败。
- 配置目录默认 `os.UserHomeDir()/.gatego-proxy`，回退 `/root/.gatego-proxy`；配置文件权限 0600，原子 rename 写盘。
- 现有 `Config` 是 `json.Unmarshal` 进 `DefaultConfig()`，新增字段必须零值兼容；`Clone` 需深拷贝新增 slice/pointer。
- 管理 API 信封、bufferedWriter、SPA fallback、router 热替换链路均复用，不重写。
- 前端 Vite + Lit + TypeScript strict + Vitest + happy-dom；全局 node_modules 软链；`go:embed` 构建产物。
- 依赖方向保持无环：`cmd -> server -> proxy -> router -> config -> util`，新增 `internal/tls`（或 `internal/cert`）放ACME/证书存储，仅被 `cmd`/`server` 引用；`proxy` 不依赖 `server`。

## 4. Approaches（已与用户确认的选择）

| 方案 | 做法 | 取舍 | 结论 |
|---|---|---|---|
| A. `x/crypto/acme/autocert` | 官方库负责签发、缓存、续签；我们接域名白名单与 challenge handler | 代码少、续签稳；依赖已确认可获取 | **选中** |
| B. 纯标准库自研 ACME v2 | 自己实现 JWS/nonce/order/challenge + 定时续签 | 零依赖；代码量与出错面大 | 不采用 |
| C. Go 管理面 + nginx 数据面 | 生成 nginx.conf 并 reload | 完全复刻 NPM；违背单二进制 | 不采用 |

管理口认证：只保护管理端口的 API + SPA（代理端口流量不受影响）；路由级 Basic Auth 单独作用于对应站点。Digest 密码按 HA1 = `MD5(username:realm:password)` 存储，浏览器弹窗走 HTTP Digest；配置里只存 HA1 与 realm，不存明文。

证书删除：从配置与本地缓存移除，不向 CA 发送 revoke。"重新签发/续签"按钮触发立即续签流程（强制走 ACME 重新下单或清缓存后触发），成功后热替换 TLS 配置。

## 5. 配置模型（config.json 增量）

```json
{
  "listen": ":80",
  "tlsListen": ":443",
  "admin": {
    "enabled": true,
    "listen": ":81",
    "tlsEnabled": false,
    "certificateID": ""
  },
  "auth": {
    "enabled": false,
    "username": "",
    "realm": "gatego-proxy",
    "ha1": ""
  },
  "acme": {
    "enabled": true,
    "email": "",
    "directoryURL": "",
    "challenge": "http-01",
    "cacheDir": ""
  },
  "gzip": { "enabled": true, "minBytes": 1024 },
  "certificates": [
    {
      "id": "c_1",
      "name": "example.com",
      "domains": ["example.com", "www.example.com"],
      "provider": "letsencrypt",
      "certPath": "",
      "keyPath": "",
      "status": "active",
      "notBefore": 0,
      "notAfter": 0,
      "renewAt": 0,
      "lastError": "",
      "createdAt": 0,
      "updatedAt": 0
    }
  ],
  "routes": [
    {
      "id": "r_1",
      "name": "site",
      "domain": "example.com",
      "target": "127.0.0.1:3000",
      "scheme": "http",
      "enabled": true,
      "preserveHost": false,
      "hostHeader": "",
      "certificateID": "c_1",
      "basicAuth": { "enabled": false, "username": "", "realm": "site", "ha1": "" },
      "createdAt": 0,
      "updatedAt": 0
    }
  ]
}
```

字段语义：

- `tlsListen`：HTTPS 监听地址，空字符串表示不启用 HTTPS 监听；默认 `:443`。
- `auth`（管理口）：`enabled=false` 时认证完全旁路；`ha1` 为 `MD5(username:realm:password)` 的十六进制串（小写）。
- `acme`：`email` 用于 LE 账户注册（可空）；`directoryURL` 空时用 LE production；`challenge` 取 `http-01` 或 `tls-alpn-01`（HTTP-01 需在 80 端口挂 challenge handler；TLS-ALPN-01 则在 443 TLS 握手阶段完成，无需 80 端口 challenge handler）；`cacheDir` 空时用 `<configDir>/certs`。
- `certificates[].provider`：`letsencrypt` 或 `custom`；custom 证书用 `certPath`/`keyPath`（落在配置目录内，由 API 写入）。
- `certificates[].status`：`pending` / `active` / `expired` / `error`；`renewAt` 驱动续签调度。
- `routes[].hostHeader`：非空时覆盖出站 `Host`；为空时回退到现有 `preserveHost` 逻辑（true 保留原始 Host，false 用 target）。
- `routes[].certificateID`：非空且证书可用时，该域名在 HTTPS 监听上提供 TLS；同一证书可被多条路由引用。
- `admin.tlsEnabled` / `admin.certificateID`：管理口 HTTPS 开关与所用证书；证书域名必须包含访问管理口的域名（浏览器 SNI 校验）；关闭时 81 为 HTTP。管理口 TLS 与代理 TLS 共用 `internal/cert` 的证书池与续签循环。
- `routes[].basicAuth`：按站点认证；`enabled=true` 且 ha1 非空才生效。

API 接受明文 `password` 输入用于计算 HA1，但持久化与响应中只返回 `ha1`，不回显 password。`GET /api/auth/status` 返回 `{enabled, authenticated}`：Digest 是无状态逐请求校验，`authenticated` 表示当前请求是否携带了有效 Digest 凭据（未开启认证时恒为 true）。浏览器负责缓存凭据并在后续请求自动带上 Authorization 头；本项目不维护服务端会话。

## 6. 运行时架构

```text
Client :80  ── ACME HTTP-01 challenge (/.well-known/acme-challenge/*) ──> challenge handler
            └─ 其他请求 ── Host 路由 ── Basic Auth(按路由) ── gzip ── ReverseProxy ── 上游
Client :443 ── TLS(按 SNI 选证书) ── 同上（无 HTTP-01 分支）
Client :81  ── [可选 TLS: admin.certificateID] ── Digest Auth(可开关) ── /api/* + SPA

后台 goroutine: 每 6h 扫描 certificates，renewAt 到期或 NotAfter 剩余 <30 天则续签
              -> 成功: 更新缓存 + config 状态/时间 + 热更新 tls.Config -> 无需重启
```

组件：

- `internal/cert`：ACME 管理器封装（基于 `autocert.Manager`）、证书存储（目录 + JSON 元数据）、`GetCertificate` 回调（按 SNI 选证书，ACME 证书由 autocert 内部缓存/续签，custom 证书从显式 map 读取）、`HTTPHandler`（仅 HTTP-01 挑战时挂到 80 端口）、后台续签循环、手动 `Renew(ctx, id)`。autocert 的 HostPolicy 从当前配置的证书域名列表动态生成（每次配置变更重建 policy）；custom 证书用 `tls.Certificate` 显式注册。对外只暴露接口给 `server`/`cmd`。
- `internal/proxy`：Director 加 `hostHeader` 优先级；Basic Auth 中间件（Digest 用标准库不可行，Basic 用 `r.BasicAuth()` + 恒定时间比较 HA1）；gzip 包装；WS/SSE 配置与测试。
- `internal/server`：新增 `/api/certificates`、`/api/settings`、`/api/auth/status`；`Run` 增加 HTTPS listener；管理口包 Digest 中间件（401 + `WWW-Authenticate: Digest realm=..., nonce=..., qop="auth", algorithm=MD5`；opaque 与 nonce 在进程生命周期内稳定）。
- `internal/config`：新结构字段、`Validate`（域名/证书引用/HA1 格式/端口冲突）、`Clone` 深拷贝。
- `web`：三页 SPA（Routes / Certificates / Settings）+ 登录弹窗/状态；路由与导航用现有手写 router。

WS/SSE 细节：

- `httputil.ReverseProxy` 原生支持 101 升级：不缓冲、不 gzip、不改 body。
- `FlushInterval: -1` 让 SSE 每次 Write 立即 flush；上游 Transport 不设整体 `Client.Timeout`，只设 `ResponseHeaderTimeout` / `IdleConnTimeout`。
- 增加单测与 E2E：WS echo 升级、SSE 多事件顺序到达、gzip 不干扰 WS/SSE。

gzip 细节：

- 包装 `http.ResponseWriter`，仅在 `Accept-Encoding` 含 gzip、无 `Content-Encoding`、状态码非 1xx/204/304、`Content-Type` 在白名单（text/*、application/json、javascript、xml 等）、且已知长度 ≥ minBytes 或流式首包到来时启用。
- `http.Flusher` / `http.Hijacker` / `io.ReaderFrom` 接口透传；`Hijacker` 存在时不压缩（WS）。
- `Content-Length` 在压缩时删除，设置 `Content-Encoding: gzip` 与 `Vary: Accept-Encoding`。

## 7. API 增量

| 方法 | 路径 | 说明 |
|---|---|---|
| GET/PUT | `/api/settings` | 读写全局设置（listen/tlsListen/admin[含 tls]/auth/acme/gzip） |
| GET | `/api/certificates` | 列出证书（含状态、到期、错误） |
| POST | `/api/certificates` | 创建 ACME 证书（domains/provider/email）或注册 custom 证书 |
| GET/PUT/DELETE | `/api/certificates/{id}` | 查看/修改/删除证书 |
| POST | `/api/certificates/{id}/renew` | 立即重新签发/续签 |
| GET | `/api/auth/status` | 返回 `{enabled, authenticated}`（Digest 无状态，无 login 端点） |

现有 `/api/routes` 不变，只是 Route 多字段。

## 8. 前端页面与视觉设计

### 8.1 设计定位

这个界面的读者是**在自己机器上运维反向代理的人**：他们看的是域名、上游、证书到期、启停状态，关心的是"哪个站点现在是不是健康的、证书还有多久过期"。视觉语言借用**网络设备的运维控制台 / 机房配线架**：冷静、精密、信息密度高，像一张时刻在工作的路由表，而不是消费级 SaaS 仪表盘。

**拒绝的通用模板感**：warm cream + 高对比衬线 + 陶土色强调色；暗黑背景 + 单一荧光绿；SaaS 圆角卡片网格 + 灰色软阴影；每个标题上面的 ALL-CAPS eyebrow；用中点连接的一串元信息。这些都不是这个产品的气质。

### 8.2 设计 token

**色彩（4–6 个命名值）**

| 名称 | HEX | 用途 |
|---|---|---|
| `--ink` | `#0E1B1A` | 主文字、深底色（深色顶栏/侧栏） |
| `--panel` | `#F7F8F5` | 主背景，冷灰白，带一点绿味 |
| `--signal` | `#0B7A6E` | 主操作色 / 正常状态（深青绿，非荧光） |
| `--alert` | `#B23A2B` | 错误、过期、危险操作 |
| `--line` | `#C9D2CE` | 分隔线、表格线、输入框边框 |
| `--muted` | `#5A6B66` | 次要文字、标签 |

**字体**

- 系统 UI 无衬线（`system-ui, -apple-system, "Segoe UI", sans-serif`）承载界面文字。
- 等宽字体（`ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`）只用于**真正的数据**：域名、上游地址、证书指纹/域名、端口、时间戳。这是配线架/路由表的语言，不是"给小标签装 monospace 当装饰"。
- 不使用第三种字体；标题靠字号/字重/字距建立层级，不靠换字体。

**布局概念**

左侧固定纵向导航（深色 `--ink` 底），右侧主区浅色。侧栏是唯一的大面积深色块——它是整个页面的"锚点"，其余部分安静。顶部一条窄的状态条显示代理/HTTPS/管理口监听状态与证书告警计数。

```text
┌──────────────┬───────────────────────────────────────────────┐
│ ▚ gatego     │ ● proxy :80   ● https :443   ▲ 1 cert expires  │
│              ├───────────────────────────────────────────────┤
│  站点        │                                               │
│  证书        │   站点列表                        [+ 新增站点] │
│  设置        │   ──────────────────────────────────────────  │
│              │   名称      域名        上游          状态    │
│  ─────────   │   ──────────────────────────────────────────  │
│  v0.2        │   site-a    a.example   127.0.0.1:3000   ●    │
│              │   site-b    b.example   api.x.com:443    ●    │
│              │                                               │
└──────────────┴───────────────────────────────────────────────┘
```

- 内容**左对齐**；表格是主要信息载体，不是卡片网格。
- 边框是信息（区分行、分组、状态），不是装饰；几乎不用阴影和圆角（最多 2px）。
- 每页一个主标题 + 一句说明这个页面做什么的短句；不加编号、不加装饰性 eyebrow。
- 表单采用"字段组 + 分组标题"：基础信息 / 转发 / TLS / 访问控制。每组一条细分隔线。
- 响应式：窄屏时侧栏折叠为顶部横向导航，表格允许横向滚动。

**动效（克制）**

- 只有一处主动画：页面首次加载时侧栏标识和状态条的一次性淡入（120ms），尊重 `prefers-reduced-motion`。
- 交互反馈用状态变化本身：启停按钮切换文案/颜色、保存后状态条短暂显示"已保存"、证书续签后到期时间变化。不做逐卡片的 fade-slide-up。

**文案原则**：界面语言统一用中文（数据值如域名/地址保持原文）。用运维人员的话，句子式、主动语态。按钮写"保存修改""立即续签""新增站点"，不写"Submit"；错误写具体原因和下一步（"证书签发失败：域名未在 80 端口解析到本机，请检查 DNS 后重试"），不写泛泛的"操作失败"。

### 8.3 页面结构

- 使用现有 `startRouter` 做 pushState/popstate，路由：`/routes`（默认）、`/certificates`、`/settings`（路径保持英文，界面文案用中文）。
- **Routes 页**：站点表格（名称 / 域名 / 上游 / 状态 / 证书 / 操作），行内启停；侧栏抽屉或下方表单编辑，字段分四组：基础（名称/域名）、转发（target/scheme/hostHeader/preserveHost）、TLS（证书下拉）、访问控制（Basic Auth 开关/用户名/密码）。
- **Certificates 页**：证书表格（域名 / 状态 / 到期时间 / 剩余天数 / 操作：续签、删除）；新建表单（provider、域名列表、email；custom 上传 cert/key）。到期临近的证书用 `--alert` 色标注剩余天数。
- **Settings 页**：三组分区——监听（HTTP/HTTPS/管理口）、ACME（开关/email/challenge/目录 URL）、管理口安全（HTTPS 开关+证书、Digest 开关/用户名/password/realm、gzip 开关/最小字节）。保存后状态条反馈。
- **登录**：管理口返回 401 + `WWW-Authenticate: Digest` 时浏览器原生弹窗；页面不自建登录表单（Digest 由浏览器处理）。`api.ts` 对 401 给出明确错误提示（"管理口已启用登录，请输入用户名和密码"）。

## 9. 测试策略

- `internal/config`：新字段默认值/Clone/Validate/向后兼容（老 JSON 无新字段仍能加载）。
- `internal/proxy`：hostHeader 优先级、Basic Auth 通过/拒绝、gzip 压缩/跳过条件、WS 升级透传、SSE 流式。
- `internal/cert`：用 ACME 测试目录或 mock 存储测签发/续签/存储/删除/手动 renew；无外网环境下用 fake 的 ACME server（httptest）。
- `internal/server`：新 API CRUD/校验、Digest 中间件（启用/关闭/错误凭据）、HTTPS listener 启停。
- `web`：三页渲染与交互、api.ts 新方法、路由导航、构建产物。
- `internal/e2e`：HTTP + HTTPS 双端口转发、ACME challenge 优先、配置热更新、WS/SSE/gzip 端到端。

## 10. 实施顺序（交给 writing-plans 细化）

1. 固定依赖：`go mod` 引入 `golang.org/x/crypto`（用 `GOPROXY=https://goproxy.cn` 拉取并固定版本）。
2. 配置模型扩展（字段、Validate、Clone、向后兼容测试）。
3. `internal/cert`：证书存储 + ACME 签发/续签/手动 renew + HTTPS 证书选择。
4. `internal/proxy`：hostHeader、Basic Auth、gzip、WS/SSE 配置与测试。
5. `internal/server`：新 API + Digest 中间件 + HTTPS listener（代理口 + 管理口可选 TLS）；管理 API 响应不回显密码。
6. `cmd`：装配 cert manager、TLS listener、后台续签循环；CLI 兼容。
7. `web`：三页 SPA + 导航 + api.ts + 登录错误提示；Vitest/tsc/build。
8. E2E + 文档更新（README、architecture.md）。

## 11. 风险与开放项

- `x/crypto` 依赖必须通过 `GOPROXY=https://goproxy.cn` 拉取并固定版本（或 vendor），否则默认 proxy.golang.org 不通会导致构建失败。
- Let's Encrypt 速率限制：手动 renew 需节流（例如同一域名 5 分钟内不重复下单），错误写回 `lastError`。
- 管理口 Digest 的 HA1 由 API 接受明文 `password` 字段在服务端计算（不落盘不回显）。管理口 HTTP 模式下密码明文传输有风险；UI 在 HTTP 模式提示建议开启管理口 HTTPS（用同一套证书机制）或仅内网访问。
- 路由级 Basic Auth 与上游 `Authorization` 头：启用后覆盖客户端原有 `Authorization`；不启用时原样透传。
- 同一域名被多条路由引用的配置校验：现有按 domain 去重，证书按域名共享，无冲突。
