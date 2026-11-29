# gatego-proxy

Go 实现的轻量统一入口反向代理服务，目标是用一个二进制替代简单场景下的 Nginx Proxy Manager。

当前项目已实现 HTTP/HTTPS 代理、证书管理、Digest 管理口认证与流式转发。核心能力：

> 统一 HTTP 入口，根据请求域名把流量转发到对应上游服务。上游可以是本机端口，也可以是远程域名加端口。

支持 Let's Encrypt ACME（HTTP-01 / TLS-ALPN-01）自动签发与续签、自定义证书、管理口 Digest 登录、站点 Basic Auth、gzip、WebSocket 与 SSE。访问日志、统计、路径重写、负载均衡暂不提供。

---

## 1. 背景与目标

当前机器上已经运行了 Nginx Proxy Manager：

- 容器镜像：`jc21/nginx-proxy-manager:latest`
- 对外端口：80 / 81 / 443
- 内部 Node 后端监听 3000
- 通过 Web UI 管理反向代理、证书、访问控制等

NPM 功能完整，但对当前需求来说偏重。实际需求是：

1. 一个统一 Web/HTTP 入口。
2. 不同域名转发到不同服务。
3. 上游服务可能是：
   - 本机端口，例如 `127.0.0.1:3000`
   - 本机其他网卡地址，例如 `192.0.2.10:8080`
   - 远程域名加端口，例如 `example.com:9000`
   - 远程 HTTPS 服务，例如 `https://api.example.com`
4. 通过 Web UI 或配置文件管理路由。
5. 修改配置后无需重启代理进程。

因此选择 **方案 A：纯 Go ReverseProxy**。

---

## 2. 方案选择

### 2.1 方案 A：纯 Go ReverseProxy（当前选择）

```text
客户端
  |
  v
gatego-proxy :80
  |
  +-- /api/*                 管理 API + Web UI
  |
  +-- Host: a.example.com  -> 127.0.0.1:3000
  +-- Host: b.example.com  -> 127.0.0.1:8080
  +-- Host: c.example.com  -> https://remote.example.com:8443
```

优点：

- 单二进制部署，无 nginx 依赖。
- 路由表在内存中，天然支持动态更新。
- 使用 Go 标准库 `net/http/httputil.ReverseProxy`，稳定性好。
- 支持 HTTP、HTTPS 上游、WebSocket、SSE 流式转发。
- 与 `llm-gatego` 的单二进制架构一致。

代价：

- 证书管理、ACME、复杂 nginx 特性需要以后自己实现。
- 极高性能静态文件和大流量场景不如 nginx，但当前场景足够。

### 2.2 方案 B：Go 管理面 + nginx 数据面（暂不采用）

```text
客户端 -> nginx(:80/:443/:81) -> 上游服务
             ^
             | 动态生成 nginx.conf + reload
        Go 管理后端 + Web UI
```

优点：

- 完全复刻 NPM 模式。
- nginx 生态成熟。

缺点：

- 不是单二进制。
- 要处理 nginx 配置生成、语法校验、reload 原子性。
- 当前需求不需要这么重。

结论：**第一阶段采用方案 A，方案 B 留作未来参考。**

---

## 3. 第一阶段范围

### 3.1 必须有

- 配置域名到上游的路由规则。
- 支持本机端口上游。
- 支持远程 `host:port` 上游。
- 支持远程 HTTPS 上游。
- 按 `Host` 匹配路由。
- 支持启用 / 禁用单条路由。
- 配置文件通过管理 API / Web UI 修改后立即生效，无需重启。
- 管理 API：
  - 列表
  - 新增
  - 修改
  - 删除
  - 启用 / 禁用
- 最小 Web UI：
  - 路由列表
  - 新增路由
  - 编辑路由
  - 删除路由
  - 启用 / 禁用

### 3.2 已支持与暂不做

- 已支持：TLS 证书 / Let's Encrypt / ACME、管理口 Digest 登录、站点 Basic Auth、gzip、WebSocket、SSE、自定义出站 Host。
- 暂不做：IP 白名单、访问日志与统计面板。
- SQLite 持久化。
- 路径重写、Header 重写。
- 负载均衡、健康检查。
- 多租户。

---

## 4. 配置模型

配置文件路径：

```text
~/.gatego-proxy/config.json
```

第一阶段配置示例：

```json
{
  "listen": ":80",
  "admin": {
    "enabled": true,
    "listen": ":81"
  },
  "routes": [
    {
      "id": "r_1",
      "name": "local-demo-3000",
      "domain": "demo.local",
      "target": "127.0.0.1:3000",
      "scheme": "http",
      "enabled": true,
      "preserveHost": false,
      "createdAt": 1760000000000,
      "updatedAt": 1760000000000
    },
    {
      "id": "r_2",
      "name": "remote-api",
      "domain": "api.example.com",
      "target": "backend.example.com:8443",
      "scheme": "https",
      "enabled": true,
      "preserveHost": false,
      "createdAt": 1760000000000,
      "updatedAt": 1760000000000
    }
  ]
}
```

### 4.1 Route 字段说明

| 字段 | 类型 | 说明 |
|---|---|---|
| `id` | string | 路由唯一 ID |
| `name` | string | 展示名称 |
| `domain` | string | 匹配请求 Host，支持端口后缀归一化，例如 `demo.local:80` 归一化为 `demo.local` |
| `target` | string | 上游地址，支持 `host:port` |
| `scheme` | string | 上游协议，`http` 或 `https`，默认 `http` |
| `enabled` | bool | 是否启用 |
| `preserveHost` | bool | 是否把原始 Host 透传给上游，默认 false |
| `createdAt` | int64 | Unix 毫秒 |
| `updatedAt` | int64 | Unix 毫秒 |

### 4.2 域名匹配规则

第一阶段只做精确匹配：

1. 读取请求 `r.Host`。
2. 去掉端口部分。
3. 转小写。
4. 在路由表中精确查找。
5. 找到且启用则转发。
6. 没找到则返回 404。

后续可扩展：

- 通配符域名：`*.example.com`
- 路径前缀：`/api`
- 默认路由 / catch-all

---

## 5. 运行时架构

```text
Client
  |
  v
gatego-proxy
  |
  +-- HTTP Server :80
  |     |
  |     +-- ProxyHandler
  |           |
  |           +-- HostRouter
  |           |     +-- RWMutex
  |           |     +-- map[domain]*Route
  |           |
  |           +-- httputil.ReverseProxy
  |
  +-- Admin Server :81
        |
        +-- /api/routes         CRUD API
        +-- /                   Web UI
```

### 5.1 为什么管理端口单独监听

第一阶段建议：

- 代理入口：`:80`
- 管理入口：`:81`

原因：

1. 避免管理 API 被路由匹配规则误伤。
2. 与 NPM 的 81 管理端口习惯一致。
3. 后续可以给管理端口单独加访问控制。

如果只有一个端口，也可以通过 `/api/*` 前缀区分，但会带来路径冲突和绕过风险。第一阶段采用双端口更稳。

---

## 6. 核心包结构

复用 `llm-gatego` 的 `cmd/internal` 分层套路：

```text
gatego-proxy/
├── cmd/gatego-proxy/
│   ├── main.go
│   └── main_test.go
├── internal/
│   ├── config/
│   │   ├── types.go
│   │   ├── load.go
│   │   ├── save.go
│   │   └── *_test.go
│   ├── router/
│   │   ├── router.go
│   │   └── router_test.go
│   ├── proxy/
│   │   ├── handler.go
│   │   ├── upstream.go
│   │   └── handler_test.go
│   ├── server/
│   │   ├── server.go
│   │   ├── api.go
│   │   ├── static.go
│   │   └── dist/
│   ├── logger/
│   │   └── logger.go
│   └── util/
│       ├── host.go
│       └── host_test.go
├── web/
│   ├── index.html
│   ├── package.json
│   ├── vite.config.ts
│   └── src/
│       ├── main.ts
│       ├── api.ts
│       ├── router.ts
│       └── pages/
│           └── routes-page.ts
├── docs/
│   └── architecture.md
├── Makefile
├── go.mod
└── README.md
```

### 6.1 包职责

| 包 | 职责 |
|---|---|
| `cmd/gatego-proxy` | CLI 入口、daemon/pidfile、启动 HTTP 服务 |
| `internal/config` | 配置结构、加载、保存、校验、ConfigManager |
| `internal/router` | 域名到路由的内存索引，线程安全读写 |
| `internal/proxy` | 构建 `httputil.ReverseProxy`，转发请求 |
| `internal/server` | 管理 API、静态资源 embed、HTTP handler 组装 |
| `internal/logger` | 结构化日志 |
| `internal/util` | Host 归一化等纯函数 |
| `web` | Lit SPA 前端 |

### 6.2 包依赖原则

保持无环：

```text
cmd -> server -> proxy -> router -> config
              -> config
              -> util
```

`proxy` 不依赖 `server`。`config` 不依赖业务层。

---

## 7. 配置即时生效设计

第一阶段不实现文件 watcher。配置变更只通过管理 API / Web UI：读取当前配置 -> 修改副本 -> 原子写盘 -> 更新内存路由表，立即生效。

### 7.1 管理 API 变更

管理 API 修改路由时：

1. 读取当前配置。
2. 修改内存中的配置副本。
3. 写入 `config.json`（先写临时文件再 rename）。
4. 调用 `ApplyConfig` 更新内存路由表。

### 7.2 并发安全

沿用 `llm-gatego` 套路：

- `ConfigManager` 内部用 `sync.RWMutex` 保护 `current *Config`。
- `GetConfig()` 返回只读副本。
- `UpdateConfig()` 写入新副本并替换指针。
- `Router` 使用 `sync.RWMutex` 保护 `map[string]*Route`。

不要在请求热路径中持锁做网络转发。正确做法是：

```text
请求进入 -> 读取目标地址快照 -> 释放锁 -> ReverseProxy 转发
```

---

## 8. 管理 API 设计

统一响应信封：

```json
{
  "ok": true,
  "data": {},
  "error": null
}
```

失败：

```json
{
  "ok": false,
  "error": {
    "code": "ROUTE_NOT_FOUND",
    "message": "route not found"
  }
}
```

### 8.1 接口列表

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/routes` | 列出路由 |
| POST | `/api/routes` | 新增路由 |
| PUT | `/api/routes/{id}` | 修改路由 |
| DELETE | `/api/routes/{id}` | 删除路由 |
| POST | `/api/routes/{id}/enable` | 启用路由 |
| POST | `/api/routes/{id}/disable` | 禁用路由 |
| GET | `/api/health` | 健康检查 |

### 8.2 新增路由请求

```json
{
  "name": "demo",
  "domain": "demo.local",
  "target": "127.0.0.1:3000",
  "scheme": "http",
  "enabled": true,
  "preserveHost": false
}
```

---

## 9. CLI 设计

沿用标准库 `flag` 风格。全局 flag 可以放在子命令之前或之后，两种写法等价：

```text
<command> [-C DIR] [-p PORT] [--admin-port PORT]
[-C DIR] [-p PORT] [--admin-port PORT] <command>

gatego-proxy start -C DIR -p PORT --admin-port PORT
gatego-proxy daemon -C DIR -p PORT --admin-port PORT
gatego-proxy stop -C DIR
gatego-proxy status -C DIR
gatego-proxy version
```

例如冒烟测试常用形式：

```bash
gatego-proxy start -C "$TMPDIR" -p 18080 --admin-port 18081
```

`__daemon` 是内部子进程标志，只接受 flag，不接受子命令。`run` 会跳过已知 flag 的值来定位子命令，只移除该子命令 token，再用现有 FlagSet 解析其余参数；未知命令和多余的位置参数会被拒绝。

默认参数：

- 配置目录：`~/.gatego-proxy`
- 代理端口：`80`
- 管理端口：`81`
- pid 文件：`~/.gatego-proxy/gatego-proxy.pid`

注意：当前机器环境里 `$HOME` 可能为空，代码中应使用 `os.UserHomeDir()`，并在失败时回退到绝对路径 `/root/.gatego-proxy`，不要依赖 shell 的 `$HOME`。

---

## 10. 前端设计

复用 `llm-gatego` 的前端工程套路：

- Vite 构建。
- Lit Web Components。
- 手写轻量 router，第一阶段可以只一个页面。
- 构建产物输出到 `web/dist`。
- Makefile 拷贝到 `internal/server/dist`。
- Go 使用 `//go:embed all:dist` 嵌入二进制。

### 10.1 页面

第一阶段只有一个页面：Routes。

功能：

- 表格展示路由列表。
- 新增 / 编辑表单。
- 删除按钮。
- 启用 / 禁用开关或按钮。
- 保存后调用管理 API，立即生效。

### 10.2 技术取舍

- 第一阶段不引入复杂状态管理。
- 不引入 UI 组件库。
- 样式保持简单，优先功能可用。
- 后续再美化。

---

## 11. Makefile 设计

实际 Makefile 目标：

```text
make test          # 仅 Go 单元测试，不依赖 web-build；E2E 在 internal/e2e，由 make e2etest 运行
make web-test      # Vitest 前端单测
make web-typecheck # tsc --noEmit 类型检查
make e2etest       # go test -tags=e2e ./internal/e2e/
make build         # web-build 后构建 dist/gatego-proxy（静态 + strip，8.5MB）
make web-build     # Vite 构建并拷贝资源到 internal/server/dist
```

正式构建使用 `CGO_ENABLED=0` + `-s -w`（静态链接 + strip）。体积、内存、启动时间的实测对比，以及为什么不用动态链接（含共享库内存的实际分析），见 [docs/build-and-runtime.md](docs/build-and-runtime.md)。

Go 工具链需要加入 PATH：

```bash
export PATH=$PATH:/usr/local/go/bin
```

运行 `make test` 不需要先执行 `make web-build`；`make build` 需要先执行（或依赖）`make web-build`。

---

## 12. 测试策略

### 12.1 单元测试

- `internal/util`：Host 归一化。
- `internal/config`：加载、保存、校验、删除、更新。
- `internal/router`：
  - 精确匹配
  - 禁用路由不命中
  - 并发读写
  - 重复域名校验
- `internal/proxy`：
  - 转发到本机 HTTP 服务
  - 转发到远程 HTTPS 上游
  - 未命中域名返回 404
  - preserveHost 行为

### 12.2 集成测试

启动两个测试上游服务：

```text
127.0.0.1:18081 -> 返回 "service-a"
127.0.0.1:18082 -> 返回 "service-b"
```

配置路由：

```text
a.test -> 127.0.0.1:18081
b.test -> 127.0.0.1:18082
```

用带 Host 头的请求验证：

```bash
curl -H 'Host: a.test' http://127.0.0.1:80/
curl -H 'Host: b.test' http://127.0.0.1:80/
```

### 12.3 管理 API 验证

```bash
curl http://127.0.0.1:81/api/routes
curl -X POST http://127.0.0.1:81/api/routes \
  -H 'Content-Type: application/json' \
  -d '{"name":"demo","domain":"demo.local","target":"127.0.0.1:3000","scheme":"http","enabled":true,"preserveHost":false}'
```

修改后立刻带 `Host: demo.local` 请求代理端口，验证无需重启。

---

## 13. 开发里程碑

### M1：最小代理内核

- 项目骨架
- config 加载
- HostRouter
- ReverseProxy
- 单元测试

验收：

```bash
make test
```

### M2：管理 API + 即时生效

- 配置保存
- routes CRUD API
- 原子更新

验收：

- 通过 API 新增路由后立即生效。

### M3：Web UI

- Lit 页面
- 列表、新增、编辑、删除、启停
- embed 到二进制

验收：

- `make build` 生成单二进制。
- 访问管理端口能看到页面并操作路由。

### M4：CLI / daemon

- start/daemon/stop/status
- pidfile
- 健康检查

验收：

```bash
gatego-proxy daemon
gatego-proxy status
gatego-proxy stop
```

---

## 14. 与 llm-gatego 的关系

`gatego-proxy` 直接复用 `llm-gatego` 的工程模式，但不复用业务代码：

| 复用项 | 说明 |
|---|---|
| 单二进制 | Go embed Web 资源 |
| cmd/internal 分层 | 保持包依赖无环 |
| ConfigGetter + RWMutex | 配置热替换 |
| Envelope API | 统一 JSON 响应 |
| Makefile | web-build + go build |
| Lit SPA | 前端组件化 |
| CLI flag 风格 | start/daemon/stop/status |

不复用：

- LLM 格式转换。
- Provider / 限流 / 计费。
- 请求日志统计。

---

## 15. 后续可扩展方向

第一阶段完成后，可以依次增加：

1. 通配符域名匹配。
2. 路径前缀路由。
3. 请求头改写。
4. 访问日志。
5. SQLite 持久化。
6. 健康检查与被动剔除。
7. 负载均衡。
8. IP 白名单。
9. 操作审计。

---


---

## 17. HTTPS、证书与管理口认证配置示例

```json
{
  "listen": ":80",
  "tlsListen": ":443",
  "admin": { "enabled": true, "listen": ":81", "tlsEnabled": false, "certificateID": "" },
  "auth": { "enabled": true, "username": "admin", "realm": "gatego-proxy", "ha1": "8493fbc53ba582fb4c044c456bdc40eb" },
  "acme": { "enabled": true, "email": "admin@example.com", "challenge": "http-01", "cacheDir": "" },
  "gzip": { "enabled": true, "minBytes": 1024 },
  "certificates": [{
    "id": "c1", "name": "example", "domains": ["example.com"],
    "provider": "letsencrypt", "status": "active",
    "certPath": "", "keyPath": "", "notBefore": 0, "notAfter": 0,
    "renewAt": 0, "lastError": "", "createdAt": 0, "updatedAt": 0
  }],
  "routes": [{
    "id": "r1", "name": "app", "domain": "example.com",
    "target": "127.0.0.1:3000", "scheme": "http", "enabled": true,
    "hostHeader": "origin.internal", "certificateID": "c1",
    "basicAuth": { "enabled": false, "username": "", "realm": "站点", "ha1": "" }
  }]
}
```

- 密码只在提交时通过 `password` 字段传入，配置与管理 API 仅保存并返回 HA1（`MD5(username:realm:password)` 的小写十六进制）。
- 管理口 `auth.enabled=true` 时使用 HTTP Digest 认证（MD5、qop=auth，带 nonce/nc 防重放）；代理流量不受影响。
- 管理口 `admin.tlsEnabled=true` 时与管理 HTTPS 共用同一套证书与 SNI 选择机制。建议开启管理口 HTTPS 后再启用登录，避免 HTTP 明文传输凭据。
- `--tls-port` 可覆盖 HTTPS 监听端口，`--port` / `--admin-port` 分别覆盖 HTTP 与管理口。
- 证书页可新建 ACME 证书、立即续签、删除；到期前 30 天自动续签，删除只移除本地证书与配置，不向 CA 吊销。
- 路由 `hostHeader` 优先于 `preserveHost` 与上游 Host；Basic Auth 启用后会覆盖上游收到的 `Authorization`。
- gzip 跳过 101 升级、SSE / 流式响应、已压缩响应与小响应；WebSocket 使用真实 Hijack，不受压缩影响。

## 16. 透传规则（Trojan / Hysteria2 / VLESS Reality）

共用 HTTPS 端口（默认 `:443`）：入口先读取 TLS ClientHello 的 SNI。
命中透传域名时把原始 TCP 字节流转发给后端，不终止 TLS；未命中则回退给现有 HTTPS 站点处理。
证书域名、HTTP 路由域名与透传域名不能重复，配置校验会拒绝冲突。

配置示例：

```json
{
  "streamRules": [
    { "id": "s1", "name": "trojan", "domain": "trojan.example.com", "protocol": "trojan", "target": "127.0.0.1:443", "enabled": true },
    { "id": "s2", "name": "hy2", "domain": "hy2.example.com", "protocol": "hy2", "target": "127.0.0.1:443", "enabled": true },
    { "id": "s3", "name": "vless", "domain": "vless.example.com", "protocol": "vless-reality", "target": "127.0.0.1:8443", "enabled": true }
  ]
}
```

管理 API：`GET/POST /api/streams`、`GET/PUT/DELETE /api/streams/{id}`、`POST /api/streams/{id}/enable|disable`；Web UI 中的“透传”页面提供同样操作。

**已知限制**：Hysteria2 的 UDP 分流仅支持 QUIC v1 ClientHello 解析；真实 QUIC Initial 的 CRYPTO 帧是加密的，当前实现无法从真实 Hysteria2 流量中提取 SNI，无法识别的包会被丢弃。TCP 透传（Trojan / VLESS Reality）不受此限制。

## 16. 当前结论

项目名：

```text
gatego-proxy
```

项目目录：

```text
~/proj/gatego-proxy
```

第一阶段目标：

```text
一个 Go 单二进制，监听统一入口，按 Host 把请求转发到配置中的上游服务；通过简单 Web UI 管理路由；修改后立即生效。
```

明确不做：

```text
证书、访问控制、统计日志、SQLite、复杂重写。
```
