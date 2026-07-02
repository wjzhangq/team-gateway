# team-gateway

一个**单点登录网关（身份感知代理 / IAP）**：内部自研服务主动注册接入，只有登录且被授权的用户才能访问，并统一审计"谁在何时访问了什么"。方案全部采用 Apache/MIT 许可组件，可商用、可整包投递到客户现场再分发。

- **数据面**：Caddy（单二进制、Admin API 热重载、on-demand TLS）
- **身份源**：Keycloak（本地账密 + 企业联邦一体）
- **控制面**：自研 Go 程序，路由与权限的**唯一事实源**——持有注册表 / RBAC / 审批 / 控制台 / 日志

---

## 架构

```
                    浏览器 / API 客户端
                          │
                          ▼
              ┌───────────────────────┐
              │   Caddy（数据面）       │  :80 / :443
              │                        │
              │  每条业务路由挂         │
              │  forward_auth ─────────┼──► /team/authz  ┐
              │                        │                 │ 判定放行/分流
              │  reverse_proxy 到上游   │◄────────────────┘ 注入身份头 + 短时 JWT
              └───────────┬────────────┘
                          │                   ┌──────────────────────────┐
          ┌───────────────┼──────────┐        │  control-plane（控制面）   │
          ▼               ▼          ▼        │  唯一事实源                │
      svc-a 上游      svc-b 上游   /team/*  ──►│  · 渲染整份 Caddyfile→/load │
                                              │  · /team/authz 判定         │
   后端拉 /team/jwks 离线验签 ◄────────────────│  · OIDC 登录 / 会话          │
                                              │  · 注册 / 审批 / RBAC        │
                                              │  · 管理控制台 / 审计日志      │
                                              └──────┬─────────┬───────────┘
                                                     ▼         ▼
                            ┌────────────┐      Postgres     Redis
                            │  Keycloak  │      注册/RBAC/    会话
                            │   (OIDC)   │      审批/日志
                            └────────────┘
```

**核心原则**：Caddy 不做自主决策；所有路由与权限判定回调控制面。鉴权逻辑绝不编入 Caddy 进程（路线 A）。

---

## 接入模式

服务通过**注册接口 + 单级审批**接入（不靠容器 label 自发现）。审批通过后占用一个目录 slug 或子域：

```
目录模式  gateway.example.com/svc-a/   →  单域名，HTTP-01 证书，剥前缀 + X-Forwarded-Prefix
域名模式  svc-a.apps.example.com       →  子域，on-demand TLS（或通配符证书，需 DNS provider）
```

两种**权限模式**：

| 模式 | 平台负责 | 细粒度 |
|------|---------|--------|
| **RBAC** | 角色（owner/manage/edit/view）+ 权限位，一级/二级作用域 | 平台托管，注入 `X-Svc-Roles` |
| **委派 delegate** | 谁能访问 + 谁是管理员 | 服务侧自管，深链跳 `admin_page_url` |

---

## 能力总览

控制面对外统一挂在 `/team/*`（保留段，不走 forward_auth）：

| 能力 | 端点 / 职责 | 规格 |
|------|------------|------|
| **服务注册与审批** | 注册申请、slug/子域校验、生命周期（pending/active/disabled） | [service-registry](openspec/specs/service-registry/spec.md) |
| **OIDC 认证与会话** | `/team/login` `/team/callback` `/team/logout`，Redis 会话 + HttpOnly cookie | [oidc-authentication](openspec/specs/oidc-authentication/spec.md) |
| **forward_auth 判定** | `/team/authz`——解析服务、校验会话、查绑定、按 Accept 分流、注入放行头 | [forward-auth-authz](openspec/specs/forward-auth-authz/spec.md) |
| **JWT 签发与验签** | 短时 JWT（`aud` 绑服务）、`/team/jwks` 公钥集、后端离线验签契约 | [jwt-issuance](openspec/specs/jwt-issuance/spec.md) |
| **访问控制** | 服务级门禁 + 双权限模式（RBAC 角色/权限位/资源级、委派） | [access-control](openspec/specs/access-control/spec.md) |
| **访问申请与审批** | `/team/request-access`，路由到服务管理员单级审批 | [access-request-approval](openspec/specs/access-request-approval/spec.md) |
| **Caddy 配置对账** | 单一渲染出口，全量渲染 → `POST /load`；`/team/tls-check` on-demand 门禁 | [caddy-config-sync](openspec/specs/caddy-config-sync/spec.md) |
| **管理控制台** | `/team/admin/*`——服务审批、用户授权、角色管理、日志查看（自校验 admin） | [admin-console](openspec/specs/admin-console/spec.md) |
| **审计日志** | 登录日志 + 经网关的访问日志，按用户/服务/时间查询 | [audit-logging](openspec/specs/audit-logging/spec.md) |
| **运行时配置** | env 契约、fail-fast 依赖校验、Redis 失联 fail-closed（503）、健康检查、密钥纪律 | [runtime-config](openspec/specs/runtime-config/spec.md) |
| **发布流水线** | 打 `v*` tag 触发 GitHub Actions 交叉编译 + 发布 | [release-pipeline](openspec/specs/release-pipeline/spec.md) |

---

## 安全铁律

- **Caddy Admin API 仅绑 `127.0.0.1:2019`**——不映射到宿主机，控制面从本机 `POST /load`；跨机才配 mTLS。
- **认证端点绝不挂 forward_auth**——`/team/authz` `/team/login` `/team/callback` `/team/jwks` `/team/tls-check` `/team/admin/*` 挂了会死循环或锁死管理员。
- **JWT 本身是安全边界**——后端可被绕过，故 `aud` 绑定目标服务、`exp` ≤ 5 分钟，防 A 服务令牌打 B 服务。
- **Redis 失联 fail-closed**——运行期 Redis 不可达时 `/team/authz` 返回 **503**（非 401），绝不降级放行。
- **Caddy `/data` 持久化**——落持久卷，避免重启重签撞 Let's Encrypt 限流。
- **密钥不泄露**——不整体打印 env，panic 脱敏，不向子进程无谓传播密钥。

---

## 快速开始

### 1. 构建自定义 Caddy

域名模式的通配符证书需要 DNS provider 模块（stock Caddy 不含），用 xcaddy 编进去：

```bash
# 带 Cloudflare DNS provider（通配符证书）
DNS_PROVIDER=cloudflare ./build/build-caddy.sh

# 多个 provider
DNS_PROVIDER="cloudflare,alidns" ./build/build-caddy.sh

# 不带 DNS 模块（目录模式 / on-demand TLS）
DNS_PROVIDER="" ./build/build-caddy.sh
```

### 2. 配置环境变量

复制 `deploy/.env.sample` 到 `deploy/.env` 并填写。所有配置（含密钥）经 env 传入，**不依赖配置文件层**：

```bash
cp deploy/.env.sample deploy/.env
# 编辑 .env：Postgres / Redis / Keycloak / JWT 签名私钥等
```

必填项缺失或依赖（PG/Redis/Keycloak）不可达时，控制面 **fail-fast 退出**，不带病启动。

生成 JWT 签名私钥：

```bash
openssl ecparam -name prime256v1 -genkey -noout -out jwt.pem
```

### 3. 整包启动

```bash
cd deploy
docker compose up -d
```

启动后控制面立即渲染一次 Caddy 配置并 `load`。健康检查：

```bash
curl http://localhost:8000/team/healthz   # 探测 PG + Redis 可达性
```

详见 [部署与接入指南](docs/deployment.md) 与 [Keycloak 对接步骤](docs/keycloak-setup.md)。

---

## 后端接入契约

接入方后端只需**离线验签**，无需回调控制面：

1. 拉 `GET /team/jwks` 获取公钥集（按 `kid` 选公钥）。
2. 校验 JWT：签名有效、`aud` = 自身服务 ID、`exp` 未过期。
3. 读身份头：`X-Auth-User`（用户 sub）、`X-Auth-Admin`、RBAC 模式下 `X-Svc-Roles`。
4. 二级作用域服务的资源请求需在 query 携带 `resource_id`。

仅当需要**即时吊销**时才回调 `GET /team/introspect?token=...`。

离线验签示例见 [`examples/backend-verify/main.go`](examples/backend-verify/main.go)。

---

## 发布

打 `v*` tag 触发 [GitHub Actions 发布流水线](.github/workflows/release.yml)：

```bash
git tag v1.0.0 && git push origin v1.0.0
```

单个 Linux runner 交叉编译（`CGO_ENABLED=0`，无需 mac runner），产出 3 个平台产物：

- `team-gateway_linux_amd64.tar.gz`
- `team-gateway_linux_arm64.tar.gz`
- `team-gateway_darwin_arm64.tar.gz`

每个 tar.gz 含 `caddy` + `control-plane` 两个二进制，附 `checksums.txt`，自动发布到 GitHub Release。

---

## 项目结构

```
cmd/control-plane/     控制面入口
internal/
├── auth/              OIDC 登录 / 会话
├── caddy/             整份配置渲染 + Admin API 下发
├── config/            env 配置加载 + fail-fast 校验
├── secret/            密钥暴露面纪律（脱敏 / RecoverAndExit）
├── server/            /team/* 端点（authz / register / approval / admin / request_access）
├── store/             Postgres + Redis 访问层
└── token/             JWT 签发 + 验签
migrations/            Postgres schema 迁移
build/                 xcaddy 构建脚本 + Dockerfile
deploy/                docker-compose 整包 + .env 样例 + Caddyfile bootstrap
examples/backend-verify/  后端离线验签示例
docs/                  部署与 Keycloak 对接文档
openspec/              规格驱动开发（specs / changes）
```

本项目采用 [OpenSpec](openspec/) 规格驱动开发，权威行为定义见 `openspec/specs/`。
