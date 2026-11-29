# gatego-proxy 已知问题与修复记录

部署到 dedirock（`dr.kkito.cn`）时发现的问题。修复均已提交（commit `d813966` + 后续修复）。

## 已修复

### 1. ACME 首次签发失败：`certificate cache miss`（阻断性）

`cache.Get` 返回自定义 `ErrCacheMiss`，但 autocert 用 `err != ErrCacheMiss` 直接比较自己的哨兵值，导致首次 HTTPS 握手永远不签发。

**修复**：返回 `autocert.ErrCacheMiss`。

### 2. `POST /api/certificates/{id}/renew` 首次 renew 失败

`Renew()` 里 `Cache.Delete()` 对不存在的条目返回 `ErrCacheMiss` 被当成致命错误。

**修复**：忽略 cache miss 错误。

### 3. 管理口 `admin.listen` 配置被 CLI 强制覆盖

`applyOverrides()` 无条件把 `c.Admin.Listen` 改成 `:<adminPort>`，配置 `127.0.0.1:81` 无效。

**修复**：用 `net.SplitHostPort` 判断，仅 host 为空时应用 CLI 端口。

### 4. 按需签发后证书元数据未更新

首次 HTTPS 握手经 autocert 签发成功后没有更新 Certificate 的 status/时间，API 一直显示 error。

**修复**：`GetCertificate()` 签发成功后调用 `syncMetadata()` → `recordSuccess()`；`recordSuccess` 支持从原始 DER 解析 Leaf。

### 5. 通配符域名路由缺失

只支持精确 Host 匹配，`*.dr.kkito.cn` 泛解析能到机器但返回 404。

**修复**：`Router` 增加 wildcards map，支持单标签 `*.domain` 匹配；精确路由优先；bare apex 和多层子域不匹配。

### 6. 通配符证书域名匹配缺失

`hostPolicy` / `GetCertificate` 只做精确字符串比较，`*.dr.kkito.cn` 证书无法用于 `foo.dr.kkito.cn` 的 SNI。

**修复**：`domainCoversHost()` helper，单标签通配匹配；`GetCertificate` 传请求 host（不是通配模式）给 autocert。

### 7. 外部证书路径 `certPath`/`keyPath` 被忽略

配置/API 有这两个字段，但 `Store.Load()` 只按 ID 找内部路径，导致外部工具（lego）签的证书无法通过 API 配进来。

**修复**：`Store.Load()` 优先使用 `c.CertPath`/`c.KeyPath`。

### 8. 不传 X-Forwarded-Host

反向代理默认把 Host 改成上游地址，上游应用拿不到原始域名（影响生成绝对 URL）。

**修复**：Director 总是设置 `X-Forwarded-Host` 为原始 Host（`preserveHost` / `hostHeader` 行为不变）。

## 仍有的限制

- **gatego-proxy 内置 ACME 不支持 DNS-01**：无法通过管理 API 直接签 `*.dr.kkito.cn` 泛域名证书。当前部署用外部 lego + west.cn exec hook 签证书，再以 `provider: custom` + `certPath/keyPath` 导入（见 `machines/dedirock/README.md`）。如需在 gatego-proxy 内原生支持 DNS-01，需引入 lego 库或自行实现 ACME DNS-01 状态机，属于更大改造。
