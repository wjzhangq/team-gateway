# admin-console Specification

## Purpose
TBD - created by archiving change caddy-sso-gateway. Update Purpose after archive.
## Requirements
### Requirement: 管理后台自校验
控制面 MUST 在 `/team/admin/*` 提供管理控制台（UI + 管理 API）。该路径 MUST NOT 走 forward_auth，而是由控制面自校验会话 + admin 角色（平台管理员或对相关服务的服务管理员）。

#### Scenario: 管理员访问控制台
- **WHEN** 平台管理员携带有效会话访问 `/team/admin/`
- **THEN** 控制面校验会话与 admin 角色后返回控制台

#### Scenario: 非管理员访问
- **WHEN** 普通登录用户访问 `/team/admin/*`
- **THEN** 控制面返回 403，不暴露管理功能

#### Scenario: 未登录访问
- **WHEN** 未登录用户访问 `/team/admin/*`
- **THEN** 按 Accept 分流（浏览器跳登录 / API 401）

### Requirement: 服务审批管理
控制台 MUST 支持列出 `pending` 服务注册、批准/拒绝，批准时触发 §caddy-config-sync 的整份重渲染与下发。

#### Scenario: 审批服务上线
- **WHEN** 管理员在控制台批准一个 pending 服务
- **THEN** 服务转 `active`、占位落库并触发 Caddy 重渲染

### Requirement: 用户授权与角色管理
控制台 MUST 支持：管理服务管理员（`service_admin`）；RBAC 模式下声明/编辑角色（`role`：名称、`perm_bits`、`is_default`）并分配用户→角色（写 `access_binding`，可含 `resource_id`）；查看/撤销 `access_binding`；处理 `access_request`。

#### Scenario: 分配角色
- **WHEN** 管理员在控制台把用户 U1 分配为服务 svc-a 的 `edit` 角色
- **THEN** 写入 `access_binding(svc-a, U1, role_id=edit)`

#### Scenario: 撤销绑定
- **WHEN** 管理员撤销某 `access_binding`
- **THEN** 该绑定被删除或置为过期，用户对该服务/资源即失去访问

#### Scenario: 委派模式深链
- **WHEN** 管理员对 delegate 模式服务发起细粒度管理
- **THEN** 控制台深链跳转到 `service.admin_page_url`

