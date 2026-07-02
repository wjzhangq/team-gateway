# Keycloak 对接说明

控制面只认 OIDC；企业身份源差异在 Keycloak 内部消化（本地用户库或 identity brokering 联邦）。本文给出最小可用配置。

## 1. 创建 Realm

用管理员登录 `http://<keycloak>:8080/`（compose 里 `KC_BOOTSTRAP_ADMIN_USERNAME/PASSWORD`）。

- 新建 realm，名称与 `KC_ISSUER` 末段一致。示例 `KC_ISSUER=http://keycloak:8080/realms/team` → realm 名 `team`。

## 2. 创建 OIDC Client（给控制面用）

- Client type: **OpenID Connect**
- Client ID: 与 `KC_CLIENT_ID` 一致（示例 `team-gateway`）
- Client authentication: **On**（confidential，会有 client secret）
- Standard flow: **On**（Authorization Code）
- Valid redirect URIs: `KC_REDIRECT_URI` 的值（示例 `https://id.example.com/team/callback`）
- 从 Credentials 页复制 secret 填入 `KC_CLIENT_SECRET`

## 3. 身份来源二选一（或并存）

### A. 本地用户库（无企业 SSO 时）
- realm 的 Users 页直接建用户 / 设密码即可，控制面认证链路不变。

### B. 企业联邦（Identity Brokering）
- Identity Providers 页添加对方 OIDC / SAML / LDAP。
- 用户经该 IdP 登录，Keycloak 统一签发 OIDC 令牌给控制面。
- 若要把来源写进登录日志，映射 IdP alias 到 id token 的 `identity_provider` claim（控制面读取此字段）。

## 4. 平台管理员标记（可选，用于 `/team/admin`）

控制面用会话里的 `PlatformAdmin` 判定平台管理员。可通过以下任一方式落地（当前实现读取会话字段，具体注入点见 `internal/auth`）：
- 在 Keycloak 给平台管理员分配一个 realm role（如 `platform-admin`），并在回调解析 id token 的 roles 时置位；或
- 直接在控制面维护平台管理员 `sub` 列表。

> 注意：服务管理员（`service_admin`）不在 Keycloak 配置，由控制台 `/team/admin/service-admins` 维护。

## 5. 验证

- 访问受保护服务 → 应 302 到 `/team/login` → Keycloak 登录页。
- 登录后回调 `/team/callback` 建立会话；`login_log` 应出现一条 `result=success`。
