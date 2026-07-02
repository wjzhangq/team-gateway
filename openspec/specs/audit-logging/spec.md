# audit-logging Specification

## Purpose
TBD - created by archiving change caddy-sso-gateway. Update Purpose after archive.
## Requirements
### Requirement: 登录日志
控制面 MUST 记录完整登录日志（登录必经网关 / IdP 回调）。字段：`id`、`user_sub`、`ts`、`ip`、`ua`、`idp`、`result`（success/failure）。

#### Scenario: 登录成功记录
- **WHEN** 用户经 Keycloak 回调 `/team/callback` 成功建立会话
- **THEN** 写入一条 `login_log`，`result=success`，含 `ip`、`ua`、`idp`

#### Scenario: 登录失败记录
- **WHEN** 回调校验失败（state 不符 / token 无效）
- **THEN** 写入一条 `login_log`，`result=failure`

### Requirement: 访问日志
控制面 MUST 记录经网关的访问日志。字段：`id`、`ts`、`user_sub`、`service_id`、`method`、`path`、`status`、`latency_ms`、`request_id`。范围仅限**经网关**的流量，MUST 接受后端直连造成的统计盲区（不承诺捕获绕过网关的流量）。

#### Scenario: 记录一次经网关访问
- **WHEN** 一次请求经 `/team/authz` 判定后被代理到上游并返回
- **THEN** 写入一条 `access_log`，含 `user_sub`、`service_id`、`method`、`path`、`status`、`latency_ms`、`request_id`

#### Scenario: 直连盲区
- **WHEN** 后端被绕过网关直连访问
- **THEN** 控制面不保证记录该流量，业务级操作日志由服务自行上报

### Requirement: 日志查询
控制面 MUST 在管理控制台提供登录日志与访问日志的查询（按用户、服务、时间范围过滤）。

#### Scenario: 按服务查询访问日志
- **WHEN** 管理员在控制台按 `service_id` + 时间范围查询
- **THEN** 返回该服务在区间内的访问日志列表

