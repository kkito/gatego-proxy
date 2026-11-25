# Architecture

第一阶段完整设计见 `docs/superpowers/specs/2026-11-25-gatego-proxy-design.md`，原始规格见 `README.md`。

## 包依赖（无环）

```
cmd/gatego-proxy
  -> internal/server
       -> internal/proxy -> internal/router -> internal/config -> internal/util
       -> internal/config
```

`proxy` 不依赖 `server`；`config` 不依赖业务层。

## 双端口

- 代理端口（默认 `:80`）：`httputil.ReverseProxy`，按请求 Host 精确匹配路由后转发到 HTTP/HTTPS 上游；未命中返回 404。
- 管理端口（默认 `:81`）：路由 CRUD / 启停 API 与 Lit SPA；`/api/*` 走 API，静态文件直接服务，其余路径返回 `index.html`（SPA fallback）。

## 配置变更

进程启动时从 `~/.gatego-proxy/config.json` 加载一次。运行中**不监听外部文件改动**，所有变更只通过管理 API / Web UI：

```
API 请求 -> ConfigManager.Mutate(Clone + 修改)
        -> Validate -> 写临时文件 + rename -> 替换内存指针
        -> onChange -> Router.Replace(新路由表) -> 立即生效
```

校验失败返回错误，不写盘、不替换内存配置。

## 测试

- `make test`：Go 单元测试，排除 `internal/e2e`。
- `make e2etest`：`internal/e2e` 下的 E2E（build tag `e2e`）。
- `make web-test` / `make web-typecheck`：前端 Vitest + TypeScript 检查。
