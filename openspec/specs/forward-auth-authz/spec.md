# forward-auth-authz Specification

## Purpose
TBD - created by archiving change caddy-sso-gateway. Update Purpose after archive.
## Requirements
### Requirement: forward_auth 判定端点
控制面 SHALL 提供 `/team/authz` 作为 Caddy `forward_auth` 的判定端点。该端点 MUST NOT 挂 forward_auth（会死循环）。它 MUST 解析目标服务、校验会话、查 `access_binding`，并据结果返回放行头或非 2xx 分流响应。

目标服务解析：**域名模式**读 `X-Forwarded-Host` 匹配子域；**目录模式**读 `X-Forwarded-Uri` 前缀（`/{slug}/`）解析。

#### Scenario: 目录模式解析服务
- **WHEN** `X-Forwarded-Uri` 为 `/svc-a/foo/bar`
- **THEN** 控制面解析目标服务为 slug=`svc-a` 的服务

#### Scenario: 域名模式解析服务
- **WHEN** `X-Forwarded-Host` 为 `svc-a.apps.example.com`
- **THEN** 控制面解析目标服务为该子域对应的服务

#### Scenario: 目标服务不存在
- **WHEN** 解析不到任何 active 服务
- **THEN** 返回 404，Caddy 将其原样透传给客户端

### Requirement: 放行与身份头注入
判定放行（已登录且有 `access_binding`）时，`/team/authz` MUST 返回 200 并在响应头中携带：`Authorization: Bearer <短时JWT>`（`aud`=目标服务 ID）、`X-Svc-Roles`（RBAC 模式下该用户在本服务角色的权限位/角色名），以及身份头 `X-Auth-User`（用户 `sub`）、`X-Auth-Admin`（`true`/`false`，是否为该服务管理员或平台管理员）。Caddy MUST 用 `copy_headers` 将这些头注入上游请求。

#### Scenario: 放行注入头
- **WHEN** 用户已登录且对目标服务有 access_binding
- **THEN** 返回 200，响应头含 `Authorization: Bearer ...`、`X-Auth-User: <sub>`、`X-Auth-Admin: <bool>`，RBAC 模式下另含 `X-Svc-Roles`

#### Scenario: 委派模式不注入细粒度角色
- **WHEN** 目标服务 `perm_mode=delegate` 且用户放行
- **THEN** 只注入身份头与 JWT，不注入 `X-Svc-Roles`（细粒度由服务侧自管）

### Requirement: 未登录按 Accept 分流
用户未登录时，`/team/authz` MUST 按 `Accept` 分流：`Accept: text/html`（浏览器）→ 302 跳 `/team/login`；否则（API）→ 401 JSON。非 2xx 响应 MUST 由 Caddy 原样透传给客户端。

#### Scenario: 浏览器未登录
- **WHEN** 未登录请求 `Accept` 含 `text/html`
- **THEN** 返回 302 指向 `/team/login`

#### Scenario: API 未登录
- **WHEN** 未登录请求 `Accept` 不含 `text/html`
- **THEN** 返回 401 JSON，不跳转

### Requirement: 无权限按 Accept 分流
用户已登录但对目标服务无 `access_binding` 时，MUST 按 `Accept` 分流：浏览器 → 302/跳转到申请页 `/team/request-access`（带目标服务标识）；API → 403 JSON。

#### Scenario: 浏览器无权限
- **WHEN** 已登录但无绑定，且 `Accept` 含 `text/html`
- **THEN** 跳转到 `/team/request-access` 并携带目标服务标识

#### Scenario: API 无权限
- **WHEN** 已登录但无绑定，且 `Accept` 不含 `text/html`
- **THEN** 返回 403 JSON

