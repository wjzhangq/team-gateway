# access-request-approval Specification

## Purpose
TBD - created by archiving change caddy-sso-gateway. Update Purpose after archive.
## Requirements
### Requirement: 服务管理员
每个服务 MUST 可指定一个或多个管理员（`service_admin` 多对多，`service_id` + `user_sub` 复合主键）。服务管理员是该服务访问申请的审批人，并可设定哪些用户可访问该服务。

#### Scenario: 指定服务管理员
- **WHEN** 平台为服务 svc-a 指定用户 U1 为管理员
- **THEN** 写入 `service_admin(svc-a, U1)`，U1 成为 svc-a 申请的审批人

### Requirement: 访问申请页
控制面 MUST 提供 `/team/request-access`（GET 展示 + POST 提交）。无权限的浏览器用户被分流至此，可对目标服务提交申请（含 `reason`）。该端点 MUST NOT 挂 forward_auth，但 MUST 要求登录会话。

#### Scenario: 展示申请页
- **WHEN** 已登录但无权限的浏览器用户被跳转到 `/team/request-access?service=svc-a`
- **THEN** 展示针对 svc-a 的申请表单

#### Scenario: 提交申请
- **WHEN** 用户提交对 svc-a 的申请
- **THEN** 创建一条 `access_request(service=svc-a, user_sub, reason, status=pending)`，并路由给 svc-a 的管理员

#### Scenario: 重复申请
- **WHEN** 用户对同一服务已有 pending 申请再次提交
- **THEN** 控制面不重复创建，提示已有待审批申请

### Requirement: 单级审批
审批 MUST 为单级，审批人 = 目标服务的管理员。批准 MUST 写入一条 `access_binding`（RBAC 模式带 `role_id`，可含 `resource_id`）；拒绝 MUST 记录 `approver_sub` 与 `decided_at`。

#### Scenario: 批准申请
- **WHEN** 服务管理员批准一条 pending 申请
- **THEN** `access_request.status` 变为 `approved`，写入 `approver_sub`、`decided_at`，并创建对应 `access_binding`

#### Scenario: 拒绝申请
- **WHEN** 服务管理员拒绝申请
- **THEN** `access_request.status` 变为 `rejected`，记录 `approver_sub`、`decided_at`，不创建绑定

#### Scenario: 非管理员无权审批
- **WHEN** 非该服务管理员尝试审批其申请
- **THEN** 控制面拒绝该操作

