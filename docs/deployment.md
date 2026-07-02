# 部署与接入指南

team-gateway = **Caddy 数据面** + **Go 控制面**（唯一事实源）+ **Keycloak**（IdP）+ **Postgres** + **Redis**。整包经 docker-compose 投递到客户现场。

---

## 1. 组件与端口

| 组件 | 作用 | 对外 | 内部 |
|---|---|---|---|
| caddy（自定义构建） | 数据面，`:80/:443`，`forward_auth` 回调控制面 | 80/443 | admin `2019`（仅内网） |
| control-plane（Go） | 渲染 Caddy 配置、`/team/*` 端点、判定 | — | `8000` |
| keycloak | OIDC 身份源（本地库 + 企业联邦） | 视部署 | `8080` |
| postgres | 注册表 / RBAC / 审批 / 日志 | — | `5432` |
| redis | 会话 | — | `6379` |

**安全铁律**（详见 `openspec` 设计 §11）：
- Caddy Admin API **不暴露到宿主机**——compose 中不映射 `2019` 端口，仅走内部网络；跨机才配 mTLS。
- 认证端点（`/team/authz` `/team/login` `/team/callback` `/team/jwks` `/team/tls-check` `/team/admin/*`）**绝不挂 forward_auth**。
- Caddy `/data` 落**持久卷**，否则重启重签撞 Let's Encrypt 限流。

---

## 2. 构建自定义 Caddy（路线 A）

域名模式的通配符证书需要 DNS provider 模块，stock Caddy 不含，必须用 xcaddy 编进去：

```bash
# 带 Cloudflare DNS provider
DNS_PROVIDER=cloudflare ./build/build-caddy.sh

# 多个 provider
DNS_PROVIDER="cloudflare,alidns" ./build/build-caddy.sh

# 不带 DNS 模块（目录模式 / on-demand TLS，stock caddy 亦可）
DNS_PROVIDER="" ./build/build-caddy.sh
```

`--with` 列表由 `DNS_PROVIDER` 驱动，不写死。产物是一个自带插件的 caddy 二进制，随镜像投递。

> **边界**：xcaddy 只打包模块，**不改判定架构**。`/team/authz` 仍是控制面 HTTP 端点，Caddy 经 `forward_auth` 回调——不把鉴权做成进程内插件（那是路线 B，非本期）。

---

## 3. 配置（全 env，decision D10）

复制 `deploy/.env.sample` 为 `deploy/.env`，按现场填写。**密钥直接进 env**——护栏见下。

必填：

| 变量 | 说明 |
|---|---|
| `PG_HOST` `PG_DB` `PG_USER` `PG_PASSWORD` | Postgres 连接（`PG_PORT` 默认 5432） |
| `REDIS_ADDR` | Redis 地址（`REDIS_PASSWORD` `REDIS_DB` 可选） |
| `KC_ISSUER` `KC_CLIENT_ID` `KC_CLIENT_SECRET` `KC_REDIRECT_URI` | Keycloak OIDC；`redirect_uri` = `/team/callback` 公网地址 |
| `BASE_DOMAIN` | 域名模式判定用的 base 域 |
| `JWT_SIGNING_KEY` | 签名私钥 PEM（RS256/ES256），见 §4 |

可选（带默认）：

| 变量 | 默认 | 说明 |
|---|---|---|
| `PG_PORT` | 5432 | |
| `PG_POOL_MAX` | 10 | 连接池上限 |
| `PG_CONNECT_TIMEOUT` | 5s | fail-fast 拨号超时 |
| `REDIS_DB` | 0 | |
| `SESSION_TTL` | 12h | 会话时长 |
| `JWT_EXP` | 5m | 令牌时长（硬上限 5m） |
| `JWT_KEY_ID` | k1 | JWKS kid |
| `RESERVED_PREFIX` | team | 保留前缀 |
| `CADDY_ADMIN` | 127.0.0.1:2019 | compose 内设 `caddy:2019` |
| `DNS_PROVIDER` | 空 | 空 = on-demand TLS |
| `COOKIE_NAME` | team_session | |
| `COOKIE_SECURE` | true | |

**密钥进 env 的护栏**（`internal/secret`）：程序内禁止整体打印 env、panic handler 脱敏。暴露面（`docker inspect` / `/proc/<pid>/environ`）由此补偿。

---

## 4. 生成 JWT 签名密钥

```bash
# ES256（推荐，短）
openssl ecparam -genkey -name prime256v1 -noout -out jwt.pem
# 或 RS256
openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out jwt.pem

# 塞进 .env（转义换行，或用你的 secret 注入机制）
JWT_SIGNING_KEY="$(cat jwt.pem)"
```

> **轮换**：密钥静态来自 env，轮换 = 改 env + 重启控制面（硬切）。短 `exp`（≤5m）兜底重启窗口。不做运行时双 kid 平滑轮换。

---

## 5. 启动

```bash
# 1) 构建自定义 caddy
DNS_PROVIDER=cloudflare ./build/build-caddy.sh

# 2) 起全栈
cd deploy && docker compose up -d

# 3) 迁移在控制面启动时自动跑（内嵌 migrations/0001_init.sql）
# 4) 控制面启动即渲染整份 Caddy 配置并 POST /load（对账）
```

Keycloak realm + client 配置见 `docs/keycloak-setup.md`。

**启动失败即退出（fail-fast）**：DB/Redis/Keycloak 任一连不上，控制面打印清晰错误并退出，不带病启动。

---

## 6. 接入方契约

### 6.1 目录模式 `portal.example.com/{slug}/*`

- 接入方**必须路径感知 / 用相对路径**——网关剥前缀并注入 `X-Forwarded-Prefix`，**不做响应体改写**。
- slug 规则：`^[a-z][a-z0-9-]{1,30}$`，禁用保留词（`team` `api` `static` `admin` 等），活跃服务内唯一。

### 6.2 域名模式 `{svc}.apps.example.com`

- 给不能带目录前缀的服务用。
- 通配符证书需 `DNS_PROVIDER`；拿不到 DNS API 时走 on-demand TLS——此时 `/team/tls-check` 门禁生效，未注册子域连证书都拿不到。

### 6.3 后端离线验签（decision D4）

后端**独立验签**，网关可被绕过，JWT 本身是安全边界：

1. 拉一次 `GET /team/jwks`（缓存；遇未知 kid 再刷新）。
2. 每请求读 `Authorization: Bearer <jwt>`。
3. 按 `kid` 选公钥验签 + 校 `aud` == 自身服务 ID + 校 `exp`。**全程离线**。
4. 仅需即时吊销的敏感场景才回调 `GET /team/introspect?token=...`。

完整示例见 `examples/backend-verify/main.go`。

后端可直接消费的明文头（便捷，但不可信——可被绕过网关伪造，安全敏感操作仍须验 JWT）：
- `X-Auth-User`：用户 `sub`
- `X-Auth-Admin`：`true`/`false`
- `X-Svc-Roles`：RBAC 模式角色/权限位（委派模式不注入）
- `X-Request-Id`：追踪 ID

### 6.4 二级（资源级）服务，如知识库

- 注册时 `scope_level=2`。
- 资源请求 **MUST 在 query 带 `resource_id`**（如 `?resource_id=kb-42`）——参与 `access_binding` 查询。
- 服务需提供资源列表接口（`resource_id` + 名称）供平台角色分配选择。

---

## 7. 权限模式

| | 模式 A：RBAC（平台托管） | 模式 B：委派 |
|---|---|---|
| 细粒度 | 平台内：服务声明角色（owner/manage/edit/view → `perm_bits`），平台 UI 分配用户→角色 | 服务侧：平台只管"谁能访问 + 谁是管理员" |
| 网关注入 | `X-Svc-Roles`（perm_bits） | 只注入身份 |
| 管理入口 | 平台控制台 | 深链跳 `service.admin_page_url` |

无权限分流：浏览器（`Accept: text/html`）→ 申请页 `/team/request-access`；API → 403 JSON。申请路由到服务管理员，单级审批，批准写一条 `access_binding`。

---

## 8. 故障姿态（decision D10）

- **Redis 运行中失联**：`/team/authz` 返回 **503**（非 401）——语义是"网关暂不可用"，避免把用户赶去同样依赖 Redis 的登录流。安全姿态 **fail-closed**（故障时不放行）。可用性靠 Redis 副本保，不在应用层降级放行。
- **健康检查**：`/team/healthz` 探测 PG/Redis，任一不可达报**不健康**，让编排层摘流量/告警。

---

## 9. 冒烟验证

```
注册服务 → 管理员审批 → 未登录访问跳转登录 → 登录 → 申请访问 →
管理员批准 → 放行 → 后端拉 JWKS 离线验签通过
```

回滚：控制面是无状态渲染器，回退二进制 + 重渲染即可；数据在 Postgres，DDL 走版本化 migration。
