# Caddy 网关方案（SSO / IAP 数据面）

> 数据面 = Caddy；身份源 = Keycloak；控制面（自研，Go）持有注册表 / RBAC / 审批 / 控制台 / 日志。
> 保留前缀采用 `/team/`。本文为完整设计：需求 → 认证 → 权限 → 配置 → 对账 → 安全。

---

## 1. 需求

### 1.1 目标
- 一个**单点登录网关（SSO / 身份感知代理 IAP）**，背后挂多个内部服务。
- 服务可**主动注册**接入；注册进来的服务**只有登录用户**才能访问。

### 1.2 路由模式
- **目录模式**：`portal.example.com/{slug}/*`。要求接入方**路径感知 / 用相对路径**（网关不做响应改写）。
- **域名模式**：`{svc}.apps.example.com`。给不能带目录前缀的服务用。

Todo: 网关把用户id，是否是管理员等信息通过header发送到backend

### 1.3 服务注册
- 服务通过**注册接口 + 审批**接入（控制面为唯一事实源）。业务容器**不自带 label 自行接入**。
- 注册项：模式（path/domain）、匹配键（slug/子域）、上游地址、权限模式、管理员、（预留 `backend_kind`：http）。

### 1.4 认证方式（摘要，详见 §2）
- **身份来源两类**：
  1. 对接**现有企业 SSO**（经 Keycloak 联邦 OIDC/SAML/LDAP）。
  2. **可选**本地用户名密码（Keycloak 内置用户库），企业无 SSO 时启用。
- 网关只认 OIDC，身份源差异在 Keycloak 内部消化。
- **后端可被绕过**：网关签发短时 JWT + 提供验签接口（JWKS / 确认接口），后端独立验签。

todo： 给出验签接口定义

### 1.5 权限设计（摘要，详见 §3）
- 可为**每个服务指定管理员**；管理员设定哪些用户可访问该服务。
- **无权限访问**：浏览器（`Accept: text/html`）→ 提示**申请**，申请**转发给服务管理员**；API（Accept 无 html）→ 直接返回 **403 无权限**。
- **两种权限模式**：
  - 模式 A（RBAC）：注册服务声明**角色 + 权限位**，平台分配用户→角色。  Todo：给出权限设计数据结构
  - 模式 B（委派）：注册服务提供一个**管理页面**，权限设置直接跳过去；**管理员由平台统一提供**。
- **授权粒度**：服务级 + 角色级即可（不上 OPA/Casbin）。
- **审批**：内部页面、**单级**、审批人 = 服务管理员。

### 1.6 通用服务（日志与统计）
- **登录日志**：完整（登录必经网关 / IdP）。
- **操作日志 / 接口基础统计**：只统计**经网关**的流量，**接受直连盲区**（后端可绕过所致）；业务级操作日志需服务自行上报。

### 1.7 规模与部署约束
- 企业内部、**规模不大**。Postgres（配置/注册/RBAC/审批/日志）+ Redis（会话）单实例带副本即可，不上 ClickHouse。
- 需**可整包投递到客户现场**（再分发）。

### 1.8 选型结论
| 层 | 选型 | 许可证 | 理由 |
|---|---|---|---|
| IdP | **Keycloak** | Apache 2.0 | 本地账密 + 企业联邦 + OIDC 签发一体，单组件 |
| 数据面 | **Caddy** | Apache 2.0 | 控制面驱动注册（非 label 发现），官方 Admin API + on-demand TLS 最贴需求；单二进制利于现场投递 |
| 控制面 | 自研（Go） | — | 注册表 / RBAC / 审批 / 控制台 / 日志，**无开箱即用** |

- 数据面用 `forward_auth` 起步；有单二进制交付需求时再把判定热路径做成 **xcaddy 插件**。
- **许可证约束**：需开源 + 可商用 + **可再分发**，优先 Apache/MIT，避开 AGPL/BSL/SSPL 及"关键功能在收费版"的开源核心（如 Zitadel v3 已转 AGPL，排除）。

---

## 2. 认证方式（详解）

### 2.1 用户侧认证
- 统一 IdP = Keycloak。网关（或前置 oauth2-proxy）走 **OIDC**，持有**会话 cookie**（Redis 存会话）。
- 两类身份源在 Keycloak 内部消化：
  - 企业有 SSO → Keycloak **identity brokering** 联邦到对方 OIDC/SAML/LDAP。
  - 企业无 SSO → 启用 Keycloak **本地用户库**（用户名密码），即"选配小服务"，无需自研。

### 2.2 后端侧认证（网关签发 JWT + JWKS 验签）
- **后端可被绕过**，所以 **JWT 本身是安全边界**，不是网络隔离。
- 网关放行时签发**短时 JWT**：`sub`（用户）、`aud`=**目标服务 ID**、`roles/scopes`、`request-id`；算法 RS256/ES256。
- `aud` 绑定服务，防 A 服务令牌被拿去打 B 服务。
- 后端验证优先**离线验签**：拉 `/team/jwks` 公钥集，校验签名 + `aud` + 过期；需即时吊销时再回调网关确认接口。

### 2.3 登录流程
```
浏览器请求受保护服务
  → 网关 forward_auth 判定：未登录 + html
  → 302 跳 /team/login → Keycloak（联邦或本地登录）
  → 回调 /team/callback → 建立会话（写 Redis + 下发 cookie）
  → 重放原请求，此时会话有效 → 进入权限校验
API（Accept 无 html）未登录 → 直接 401 JSON，不跳转
```

---

## 3. 权限设计（详解）

### 3.1 服务级门禁
- 注册服务默认**仅登录用户可访问**；再由"用户对该服务有无 `access_binding`"决定放行。
- 无权限分流（在 `/team/authz` 内表达）：
  - 浏览器（`Accept: text/html`）→ 申请页（`/team/request-access`）。
  - API（Accept 无 html）→ **403 JSON**。

### 3.2 双权限模式（RBAC / 委派）

todo：平台托管权限可以具体一些， 角色分为 owner， 可管理，可改动， 可查看，需要分2种场景，agent管理 时1级， 知识库是二级，不同知识库设计不同角色，需要服务提供资源列表，id+资源名称， 资源请求时候必须在query参数中带上资源id。

靠 `service.perm_mode` 一个字段分流，**判定链路一致**（两模式都查 `access_binding`），区别只在细粒度：

| | 模式 A：RBAC（平台托管） | 模式 B：委派 |
|---|---|---|
| 细粒度配置 | 平台内。服务声明**角色 + 权限位**，平台 UI 分配用户→角色 | 服务侧。平台只管"谁能访问 + 谁是管理员" |
| 网关注入 | 把 `role.perm_bits` 注入 JWT 的 `X-Svc-Roles`，后端据此判细粒度 | 只注入身份；细粒度不管 |
| 管理入口 | 平台控制台 | 平台深链跳 `service.admin_page_url`，**管理员由平台统一提供** |

- 权限位（bitmask）适用于"服务级 + 角色级"；若将来要资源级再换策略引擎。

### 3.3 申请与审批
- 每服务管理员：`service_admin`（多对多）。
- 流程：无权限用户在申请页提交 → 路由到**该服务的管理员** → **单级审批** → 批准即写一条 `access_binding`（RBAC 模式带 `role_id`）。

### 3.4 数据模型（权限相关，用户主体来自 Keycloak，用 `sub` 关联）
- `service`：`id`,`name`,`mode`(path/domain),`match_key`,`upstream_url`,`backend_kind`,`perm_mode`(rbac/delegate),`admin_page_url`,`status`,`owner_sub`
- `service_admin`：`service_id`,`user_sub`（复合主键）
- `role`（仅 rbac）：`id`,`service_id`,`name`,`perm_bits`(bigint),`is_default`
- `access_binding`：`id`,`service_id`,`user_sub`,`role_id`(可空),`granted_by`,`granted_at`,`expires_at`
- `access_request`：`id`,`service_id`,`user_sub`,`reason`,`status`(pending/approved/rejected),`approver_sub`,`decided_at`
- `login_log`：`id`,`user_sub`,`ts`,`ip`,`ua`,`idp`,`result`
- `access_log`：`id`,`ts`,`user_sub`,`service_id`,`method`,`path`,`status`,`latency_ms`,`request_id`

---

## 4. 方案概览（架构）

- **事实源**：注册表。任何路由/证书策略都由控制面从注册表渲染，Caddy 不做自主决策。
- **执行方式**：注册表变化 → 控制面渲染**整份 Caddy 配置** → `POST /load` 给 Admin API → 零停机热重载。全量声明式、幂等、重启安全。
- **鉴权方式**：每条业务路由用 `forward_auth` 把判定委派给 `/team/authz`；放行时注入短时 JWT，非 2xx 响应原样回给客户端（承载 Accept 分流）。
- **动态证书**：域名模式优先通配符证书；拿不到 DNS API 时用 on-demand TLS，由 `ask` 端点按注册表放行签发。

---

## 5. 命名空间设计（`/team/` 保留前缀）

平台自身（认证端点 + 管理后台）全部收进保留顶段 `/team/`；注册服务只能拿 `/team/` 之外的 slug，两者从命名与匹配顺序上都不可能冲突。

### 保留路径（平台自用）
| 路径 | 用途 | 是否挂 forward_auth |
|---|---|---|
| `/team/authz` | forward_auth 判定端点（Caddy 内部调用） | 否（会死循环） |
| `/team/login` `/team/logout` `/team/callback` | OIDC 登录 / 登出 / 回调 | 否 |
| `/team/jwks` | 后端验签用公钥集 | 否 |
| `/team/request-access` | 无权限时的申请页 | 否 |
| `/team/admin/*` | 管理后台（控制台 UI + 管理 API） | 否，由控制面自校验 admin 角色 |
| `/team/tls-check` | on-demand TLS 的 `ask` 门禁 | 否（Caddy 直连控制面） |
| `/team/healthz` | 健康检查 | 否 |

### 注册服务 slug 规则
- 目录模式占用 `/{slug}/*`；校验 `^[a-z][a-z0-9-]{1,30}$`；禁止等于保留段 `team`，并可维护小保留词表（`api` `static` `admin` 等）；活跃服务内唯一。

---

## 6. 对接契约

### 6.1 `ask`（动态证书门禁）
```
GET /team/tls-check?domain=svc-a.apps.example.com
→ 2xx  已注册且 active 的服务 → 允许签证书
→ 4xx  其它 → 拒签，TLS 握手失败
```
要求：按域名索引的**常量时间**查询、几毫秒返回；不做 DNS/网络调用；加速率限制/白名单。

### 6.2 `/team/authz`（forward_auth 判定）
控制面：**域名模式**读 `X-Forwarded-Host`、**目录模式**读 `X-Forwarded-Uri` 前缀解析服务 → 校验会话 → 查 `access_binding`。返回：
```
放行     → 200 + 响应头 Authorization: Bearer <短时JWT(aud=服务ID)>、X-Svc-Roles
未登录   + html → 302 跳 /team/login；未登录 + api → 401 JSON
无权限   + html → 申请页 /team/request-access；无权限 + api → 403 JSON
```
Caddy 用 `copy_headers` 注入放行头；非 2xx 响应**原样透传**给客户端。

### 6.3 后端验签
后端拉 `/team/jwks` 离线验签，校验 `aud`=自身服务 + 过期；需即时吊销再回调确认接口。

---

## 7. 目录模式配置

`handle` 块**按书写顺序、首个匹配生效**——保留段最前，服务段其次，404 兜底。

```caddyfile
{
    admin 127.0.0.1:2019
    on_demand_tls { ask http://control-plane:8000/team/tls-check }
}

portal.example.com {
    # 1) 平台自身：认证端点 + 管理后台。绝不挂 forward_auth。
    handle /team/* {
        reverse_proxy control-plane:8000
    }

    # 2) 注册服务（目录模式）—— 控制面按服务渲染
    handle /svc-a/* {
        forward_auth control-plane:8000 {
            uri /team/authz
            copy_headers Authorization X-Svc-Roles
        }
        handle_path /svc-a/* {
            reverse_proxy svc-a-upstream:8080 {
                header_up X-Forwarded-Prefix /svc-a
            }
        }
    }
    # handle /svc-b/* { ...同上... }

    # 3) 兜底
    handle {
        respond 404
    }
}
```
要点：`forward_auth` 先于内层 `handle_path`，`/team/authz` 拿到**原始路径**；`handle_path` 剥前缀 + `X-Forwarded-Prefix` 让服务拼回链接；若服务要收完整路径，换成 `handle` + `reverse_proxy` 只留 `X-Forwarded-Prefix`。

---

## 8. 域名模式配置

平台放**固定已知域**（证书预签，控制面挂了门户也在）；每个注册服务 = base 域下一个子域。

### 平台域（固定）
```caddyfile
id.example.com {
    handle /team/* { reverse_proxy control-plane:8000 }
    handle         { reverse_proxy control-plane:8000 }   # 门户 / 应用列表
}
```

### 方案 A：通配符证书（推荐，能管 DNS 区时）
```caddyfile
*.apps.example.com {
    tls { dns cloudflare {env.CF_TOKEN} }
    forward_auth control-plane:8000 {
        uri /team/authz
        copy_headers Authorization X-Svc-Roles
    }
    @svc-a host svc-a.apps.example.com
    reverse_proxy @svc-a svc-a-upstream:8080
    @svc-b host svc-b.apps.example.com
    reverse_proxy @svc-b svc-b-upstream:8080
    handle { respond 404 }
}
```
DNS 侧一条 `*.apps.example.com` 泛解析指向网关。指定注册服务 = 控制面为每个活跃服务渲染一行 `@svc host <子域>` + `reverse_proxy @svc <上游>`。

### 方案 B：on-demand 证书（拿不到 DNS API 时）
```caddyfile
svc-a.apps.example.com {
    tls { on_demand }
    forward_auth control-plane:8000 { uri /team/authz  copy_headers Authorization X-Svc-Roles }
    reverse_proxy svc-a-upstream:8080
}
```
此时 `/team/tls-check` 必须生效：未注册子域连证书都拿不到——这就是域名模式的"指定"门禁。

---

## 9. 服务如何占用目录 / 子域

占位发生在**注册审批通过时**：
1. **校验**：目录模式校验 slug（§5）；域名模式校验子域在 base 域下且唯一。
2. **落库**：`service.mode`、`service.match_key`、`service.upstream`、`perm_mode`。
3. **下发**：控制面渲染**整份 Caddyfile** → `POST /load` → 零停机热重载。
4. **下线/改配**：同样全量渲染再 `load`，幂等。**不要** patch 单条，也**不要**用 autosave 当事实源。

冲突不可能：平台在保留 `/team/` 下、slug 禁 `team`，且 `handle /team/*` 写在服务段之前。

---

## 10. 配置对账（注册表 → 渲染 → `/load`）
```
注册表变更 / 启动
  → 查询全部 active 服务
  → 渲染整份 Caddy 配置（平台段固定 + 每 path 服务一段 + 每 domain 服务一 site/matcher）
  → POST http://127.0.0.1:2019/load
  → Caddy 适配并零停机热重载
```
启动即渲染一次、load 一次 → 与事件驱动同路径、天然幂等。保持**单一渲染出口**。

---

## 11. 安全铁律（投递客户现场尤其）
- **认证端点绝不挂 forward_auth**：`/team/authz` `/team/login` `/team/callback` 由控制面直接服务，挂上会死循环。
- **管理后台自校验**：`/team/admin/*` 不走 forward_auth，由控制面校验会话 + admin 角色。
- **Admin API 不裸暴露**：`admin` 只绑 `127.0.0.1:2019`；跨机才配 mTLS。
- **证书持久化**：`/data` 落持久卷，否则重启重签、撞 Let's Encrypt 限流。
- **`ask` 端点要快且限流**：常量时间查库 + 速率限制/白名单，防随机域名刷签。
- **单一事实源**：任何人不手改 Caddy 配置，一切经控制面渲染 `/load`。

---

## 附：控制面需实现的端点清单
| 端点 | 方法 | 调用方 | 说明 |
|---|---|---|---|
| `/team/tls-check` | GET | Caddy（ask） | 域名门禁，2xx 放行签证书 |
| `/team/authz` | 任意 | Caddy（forward_auth） | 判定 + Accept 分流 + 签 JWT |
| `/team/login` `/team/callback` `/team/logout` | GET | 浏览器 | OIDC 流程 |
| `/team/jwks` | GET | 后端服务 | 验签公钥集 |
| `/team/request-access` | GET/POST | 浏览器 | 申请页 + 提交（转发管理员） |
| `/team/admin/*` | 任意 | 浏览器/管理员 | 控制台 UI + 管理 API |
| `/team/healthz` | GET | 探针 | 健康检查 |
| `POST /load`（`127.0.0.1:2019`） | POST | 控制面 | 推送整份 Caddy 配置 |

todo: 给出数据结构设计
