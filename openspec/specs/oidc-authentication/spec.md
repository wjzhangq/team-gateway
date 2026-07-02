# oidc-authentication Specification

## Purpose
TBD - created by archiving change caddy-sso-gateway. Update Purpose after archive.
## Requirements
### Requirement: OIDC 登录流程
控制面 SHALL 作为 OIDC 依赖方对接 Keycloak，提供 `/team/login`、`/team/callback`、`/team/logout`。登录成功后 MUST 建立会话（写 Redis）并下发会话 cookie。网关只认 OIDC；企业身份源差异 MUST 在 Keycloak 内部（identity brokering）消化，控制面不感知具体联邦协议。

#### Scenario: 浏览器发起登录
- **WHEN** 未登录浏览器被重定向到 `/team/login`
- **THEN** 控制面带 state 跳转到 Keycloak 授权端点

#### Scenario: 回调建立会话
- **WHEN** Keycloak 回调 `/team/callback` 且授权码有效
- **THEN** 控制面用授权码换取令牌、校验后写 Redis 会话、下发会话 cookie，并重放/重定向回原请求

#### Scenario: state 不匹配
- **WHEN** 回调的 state 与会话不符
- **THEN** 控制面拒绝并返回错误，不建立会话

### Requirement: 会话管理
会话 MUST 存于 Redis 并有过期时间；会话 cookie MUST 为 `HttpOnly`、`Secure`、`SameSite`。`/team/logout` MUST 使 Redis 会话失效并清除 cookie。

#### Scenario: 会话有效
- **WHEN** 请求携带有效会话 cookie 且 Redis 中会话未过期
- **THEN** 视为已登录，携带其 `sub` 进入权限校验

#### Scenario: 登出
- **WHEN** 用户访问 `/team/logout`
- **THEN** 控制面删除 Redis 会话并清除 cookie，后续请求视为未登录

### Requirement: 本地用户库选配
当企业无 SSO 时，部署 SHALL 可启用 Keycloak 内置用户库（用户名密码）作为身份源，无需控制面额外自研；控制面认证链路不变。

#### Scenario: 无 SSO 环境登录
- **WHEN** 部署仅启用 Keycloak 本地用户库
- **THEN** 用户以用户名密码在 Keycloak 登录，控制面照常经 OIDC 回调建立会话

