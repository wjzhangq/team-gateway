# caddy-config-sync Specification

## Purpose
TBD - created by archiving change caddy-sso-gateway. Update Purpose after archive.
## Requirements
### Requirement: 单一渲染出口
控制面 SHALL 有唯一的 Caddy 配置渲染出口：查询全部 `active` 服务 → 渲染**整份** Caddy 配置（平台段固定 + 每 path 服务一段 + 每 domain 服务一 site/matcher）→ `POST http://127.0.0.1:2019/load`。任何路由/证书策略 MUST 由注册表渲染得出；任何人 MUST NOT 手改 Caddy 配置或用 autosave 当事实源。

#### Scenario: 注册表变更触发对账
- **WHEN** 有服务被审批、下线或改配
- **THEN** 控制面全量渲染并 `POST /load`，Caddy 零停机热重载

#### Scenario: 启动即对账
- **WHEN** 控制面启动
- **THEN** 它立即渲染一次并 `load` 一次，与事件驱动走同一路径，结果幂等

#### Scenario: 拒绝单条 patch
- **WHEN** 需要变更某单个服务的路由
- **THEN** 控制面重渲染整份配置再 `load`，MUST NOT 对 Admin API 做单条 patch

### Requirement: 保留段优先渲染
渲染出的配置 MUST 将平台保留段 `handle /team/*`（reverse_proxy 到控制面）写在所有注册服务段**之前**，末尾以 404 兜底。保留段 MUST NOT 挂 `forward_auth`。

#### Scenario: 保留段与服务段顺序
- **WHEN** 渲染目录模式配置
- **THEN** `handle /team/*` 在任何 `handle /{slug}/*` 之前出现，`handle { respond 404 }` 在最后

### Requirement: 目录模式路由渲染
对每个 `mode=path` 的活跃服务，渲染 MUST 生成一段 `handle /{slug}/*`，内含 `forward_auth` 到 `/team/authz`（`copy_headers` 注入放行头）先于内层 `handle_path /{slug}/*`，`handle_path` 剥前缀并设 `X-Forwarded-Prefix`。

#### Scenario: 渲染一个目录服务
- **WHEN** 服务 slug=`svc-a`、upstream=`svc-a-upstream:8080`
- **THEN** 生成的段中 `forward_auth` 先执行使 `/team/authz` 拿到原始路径，随后 `handle_path` 剥掉 `/svc-a` 前缀并注入 `X-Forwarded-Prefix: /svc-a`

### Requirement: 域名模式路由渲染
对 `mode=domain` 的活跃服务，渲染 MUST 生成子域 matcher + reverse_proxy。有 DNS API 时用通配符证书站点（`*.apps.example.com` + `tls { dns ... }`）；无 DNS API 时每子域一个 `tls { on_demand }` 站点。平台固定域证书 MUST 预签。

#### Scenario: 通配符模式
- **WHEN** 配置了 DNS API 且有活跃域名服务 `svc-a`、`svc-b`
- **THEN** 在 `*.apps.example.com` 站点内为每个服务渲染一行 `@svc host <子域>` + `reverse_proxy @svc <上游>`

#### Scenario: on-demand 模式
- **WHEN** 无 DNS API
- **THEN** 为每个活跃子域渲染独立 `tls { on_demand }` 站点，且依赖 `/team/tls-check` 门禁签证书

### Requirement: on-demand TLS 门禁
控制面 SHALL 提供 `GET /team/tls-check?domain=<host>`：已注册且 `active` 的服务域返回 2xx 放行签证书，其它返回 4xx 拒签。该端点 MUST 按域名做常量时间查询、几毫秒返回、不做 DNS/网络调用，并加速率限制/白名单防随机域名刷签。

#### Scenario: 放行已注册域
- **WHEN** 查询的 domain 命中一个 active 域名服务
- **THEN** 返回 2xx，Caddy 允许为该域签证书

#### Scenario: 拒绝未注册域
- **WHEN** 查询的 domain 未注册或非 active
- **THEN** 返回 4xx，TLS 握手失败，证书不被签发

### Requirement: Admin API 隔离与证书持久化
Caddy Admin API MUST 仅绑 `127.0.0.1:2019`（跨机才配 mTLS）。Caddy `/data` MUST 落持久卷以持久化证书，避免重启重签撞 Let's Encrypt 限流。

#### Scenario: Admin 不裸暴露
- **WHEN** 部署渲染的配置
- **THEN** `admin` 指令绑定 `127.0.0.1:2019`，控制面从本机 `POST /load`

