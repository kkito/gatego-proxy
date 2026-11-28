# gatego-proxy 已知问题（部署到 dedirock 时发现，2026-11-29）

部署到 `dr.kkito.cn` 时发现并已在本地修复以下问题（代码改动未提交，需项目侧 review/merge）：

## 1. ACME 首次签发失败：`certificate cache miss`（**阻断性问题**）

`internal/cert/store.go` 的 `cache.Get` 返回自定义 `ErrCacheMiss`，但 `autocert` 用 `err != ErrCacheMiss` 直接比较自己的哨兵值，导致首次 HTTPS 握手报 TLS internal error，永远不触发签发。

**修复**：返回 `autocert.ErrCacheMiss`（直接导入 `golang.org/x/crypto/acme/autocert`）。

## 2. `POST /api/certificates/{id}/renew` 首次 renew 失败

`internal/cert/manager.go` 的 `Renew()` 里 `m.acme.Cache.Delete()` 对不存在的缓存条目返回 `ErrCacheMiss` 被当成致命错误。

**修复**：忽略 `errors.Is(err, ErrCacheMiss)`，继续走签发流程。

## 3. 管理口 `admin.listen` 配置被 CLI 强制覆盖

`cmd/gatego-proxy/main.go` 的 `applyOverrides()` 无条件把 `c.Admin.Listen` 改成 `:<adminPort>`，配置文件里写 `127.0.0.1:81` 无效，管理口公网暴露。

**修复**：用 `net.SplitHostPort` 判断，只有 host 为空时才应用 CLI 端口。注意：修复后需停服务改配置再启动（运行中通过 API 保存配置会把内存里的旧值写回磁盘）。

## 4. 功能缺口（未修，属于增强需求）

- **通配符路由**：`internal/router` 只做精确 Host 匹配，`*.dr.kkito.cn` 这种泛域名无法路由
- **DNS-01 ACME**：只支持 http-01 / tls-alpn-01，无法签泛域名证书
- **X-Forwarded-Host**：反向代理不设置该头，上游拿不到原始域名（可用 `preserveHost=true` 绕过）

## 5. 按需签发后证书元数据未更新（轻微，不影响功能）

首次 HTTPS 握手通过 `GetCertificate` → `autocert` 签发成功后，`Manager.GetCertificate()` 没有调用 `recordSuccess()`，所以管理 API 里证书仍显示 `status: error, lastError: certificate cache miss`，尽管证书文件已存在且 HTTPS 正常工作。重启服务后 autocert 从缓存加载，状态也不会自动修正。

**建议**：在 `GetCertificate()` 签发成功后同步更新对应 Certificate 的 status/NotBefore/NotAfter/RenewAt。
