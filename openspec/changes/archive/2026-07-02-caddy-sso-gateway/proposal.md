## Why

内部有多个自研服务，各自实现登录与权限，重复且不一致，也无法统一审计"谁在什么时候访问了什么"。需要一个**单点登录网关（SSO / 身份感知代理 IAP）**：服务主动注册接入，只有登录且被授权的用户才能访问，且方案需开源可商用、可整包投递到客户现场再分发。

数据面用 Caddy（单二进制、Admin API 热重载、on-demand TLS），身份源用 Keycloak（本地账密 + 企业联邦一体），控制面自研（Go）持有注册表 / RBAC / 审批 / 控制台 / 日志这些无开箱即用的部分。

## What Changes

- 新增自研 Go **控制面**，作为路由与权限的**唯一事实源**；Caddy 不做自主决策。
- 服务通过**注册接口 + 单级审批**接入（不靠容器 label 自发现）；审批通过后占用目录 slug 或子域。
- 控制面从注册表**渲染整份 Caddyfile → `POST /load`** 给 Admin API，零停机热重载、幂等、重启安全。
- 每条业务路由挂 Caddy `forward_auth` → 控制面 `/team/authz` 判定：未登录/无权限按 `Accept` 分流（html 跳转/申请页；api 返回 401/403 JSON）。
- 接入 Keycloak **OIDC** 登录，会话存 Redis + cookie；企业 SSO 经 Keycloak identity brokering 消化。
- 网关放行时签发**短时 JWT**（`aud`=目标服务 ID）并注入身份头（用户 id、是否管理员、角色）；后端拉 `/team/jwks` **离线验签**，令牌本身是安全边界。
- **两种权限模式**：模式 A（RBAC，平台托管角色 + 权限位）、模式 B（委派，深链跳服务自有管理页）。
- 无权限用户可**申请访问**，路由到服务管理员单级审批，批准即写 `access_binding`。
- 通用**审计**：完整登录日志 + 经网关的访问日志（接受直连盲区）。
- 提供 `/team/admin/*` **管理控制台**（服务审批、用户授权、角色管理、日志查看），由控制面自校验 admin 角色。
- 控制面运行时配置全部经 **env 变量**（DB/Redis/Keycloak/网关/密钥），启动时依赖连不上即 **fail-fast**；Redis 运行中失联 authz 返回 **503**（fail-closed）。
- 用 **xcaddy** 构建自定义 Caddy 二进制（路线 A：打包 DNS provider 等模块，`--with` 列表可配），随 docker-compose 整包交付现场。

## Capabilities

### New Capabilities
- `service-registry`: 服务注册与单级审批、目录 slug / 子域名的校验与占用、`service` 及相关配置为唯一事实源。
- `caddy-config-sync`: 从注册表渲染整份 Caddy 配置并经 Admin API `POST /load` 对账下发；`/team/tls-check` 动态证书门禁（on-demand TLS ask）。
- `oidc-authentication`: 对接 Keycloak 的 OIDC 登录 / 登出 / 回调、Redis 会话 + cookie，企业身份源经 Keycloak 联邦。
- `forward-auth-authz`: `/team/authz` forward_auth 判定端点——解析目标服务、校验会话与 `access_binding`、按 `Accept` 分流、放行时注入身份头。
- `jwt-issuance`: 短时 JWT 签发（`aud` 绑服务、身份/角色声明）与 `/team/jwks` 公钥集，供后端离线验签。
- `access-control`: 服务级门禁 + 双权限模式（RBAC 角色/权限位/资源级、委派），用户→角色/资源的授权绑定。
- `access-request-approval`: 无权限申请页与单级审批流，审批人 = 服务管理员，批准落 `access_binding`。
- `audit-logging`: 登录日志与访问日志的采集与查询。
- `admin-console`: `/team/admin/*` 控制台 UI + 管理 API，自校验会话 + admin 角色。
- `runtime-config`: 控制面运行时配置契约——env 变量清单、启动 fail-fast 依赖校验、Redis 失联 fail-closed（503）、健康检查依赖探测、密钥不打印纪律；及 xcaddy 打包自定义 Caddy 的交付。

### Modified Capabilities
<!-- 首次引入，无既有 spec 需修改。 -->

## Impact

- **新增服务**：Go 控制面（HTTP 服务，监听 `/team/*` 与 Caddy Admin `POST /load` 客户端）。
- **新增基础设施**：Caddy（数据面）、Keycloak（IdP）、Postgres（注册/RBAC/审批/日志）、Redis（会话）；单实例带副本，需可整包投递现场。
- **对接契约**：注册服务需路径感知/相对路径（目录模式），或提供子域（域名模式）；后端需拉 `/team/jwks` 验签、按 query 参数 `resource_id` 表达资源级请求（RBAC 二级场景）。
- **许可证约束**：全部组件 Apache/MIT，避开 AGPL/BSL/SSPL 及开源核心收费模式。
- **安全边界**：Caddy Admin API 仅绑 `127.0.0.1:2019`；认证端点绝不挂 forward_auth；`/data` 证书持久化。
