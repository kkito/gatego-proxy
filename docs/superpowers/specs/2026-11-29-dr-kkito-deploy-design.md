# 部署 gatego-proxy 到 dedirock（dr.kkito.cn）设计

## 意图

把 gatego-proxy 单二进制反向代理部署到 dedirock（美国 VPS，`104.168.90.85`），配好 `dr.kkito.cn` / `*.dr.kkito.cn` 的 DNS，起一个简单自测页面，验证 HTTP 和 HTTPS 访问都正常。目标是先跑通端到端链路，后续按需扩展子域名。

## 目标 / 非目标

- 目标：HTTP(:80) + HTTPS(:443) 代理可用，证书由 ACME http-01 自动签发；`dr.kkito.cn` 和一个测试子域名能访问到自测页面；管理口可用。
- 非目标：泛域名证书（需 DNS-01，项目当前不支持）、通配符路由（代码当前只精确匹配）、管理口公网暴露（仅本机/内网访问）。
- 反目标：改 gatego-proxy 业务逻辑。发现的问题记录下来反馈给项目。

## 约束 / 现状

- dedirock：Ubuntu 26.04 x86_64，80/443 空闲，只有 SSH 在跑。
- gatego-proxy：单二进制（Go embed Web UI），支持 http-01 / tls-alpn-01 ACME、Digest 管理口认证、精确 Host 路由。
- DNS：西部数码，`/root/proj/machines/components/dns/dns.sh` 可加记录；`kkito.cn` 现有 A 记录无 `dr`。
- dedirock 只有一个可用公网 IPv6（上游网关绑定 MAC），容器/新 MAC 不通；本方案全部用宿主机原生网络，不碰 Docker。
- 用户已授权自行决策、直接实施。

## 方案（所选）

- **DNS**：加 `dr` → `104.168.90.85`（A），`*.dr` → `104.168.90.85`（A，泛解析兜底）。
- **部署**：`scp dist/gatego-proxy` 到 dedirock `/opt/gatego-proxy/gatego-proxy`，配置目录 `/root/.gatego-proxy/config.json`，systemd unit `gatego-proxy.service` 管理 start/stop/restart。
- **自测页面**：dedirock 本机起一个极简 Go/Python HTTP server 监听 `127.0.0.1:18080`，返回一个包含域名/时间的简单 HTML 页面，systemd 管理；作为 `dr.kkito.cn` 和 `test.dr.kkito.cn` 的上游。
- **HTTPS**：ACME http-01，签 `dr.kkito.cn` 和 `test.dr.kkito.cn` 各一张证书（不是泛域名证书），路由绑定对应 `certificateID`。
- **管理口**：监听 `:81` 但仅绑 `127.0.0.1`，避免公网暴露；若项目不支持分别绑定地址，则靠 iptables 限制 81 端口仅本机访问。
- **泛域名限制**：`*.dr.kkito.cn` 的 DNS 解析会到 dedirock，但没有通配符路由和证书时返回 404/无证书——这是当前项目能力边界，记录反馈。

## 步骤概要

1. DNS 加记录。
2. 上传二进制 + 写配置 + systemd，启动。
3. 起自测页面服务。
4. 通过管理 API 配路由 + 证书，触发 ACME 签发。
5. curl 验证 HTTP/HTTPS、证书 CN/SAN、重定向。
6. 整理发现的问题（通配符、DNS-01、管理口绑定等）反馈。
