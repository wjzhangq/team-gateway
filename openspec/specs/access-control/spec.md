# access-control Specification

## Purpose
TBD - created by archiving change caddy-sso-gateway. Update Purpose after archive.
## Requirements
### Requirement: 服务级门禁
注册服务默认 MUST 仅登录用户可访问；是否放行 MUST 由"用户对该服务是否存在有效 `access_binding`"决定。无绑定即视为无权限。

#### Scenario: 有绑定放行
- **WHEN** 已登录用户对目标服务存在未过期的 `access_binding`
- **THEN** 门禁放行，进入 JWT 签发

#### Scenario: 无绑定拦截
- **WHEN** 已登录用户对目标服务无 `access_binding`
- **THEN** 门禁判定无权限，按 Accept 分流（申请页或 403）

### Requirement: 双权限模式分流
服务 MUST 通过 `service.perm_mode`（`rbac` / `delegate`）单字段分流，两模式判定链路一致（都查 `access_binding`），区别仅在细粒度处理：
- **RBAC（平台托管）**：服务声明角色 + 权限位，平台 UI 分配用户→角色；放行时把 `role.perm_bits` 注入 JWT 与 `X-Svc-Roles`，后端据此判细粒度。
- **委派（delegate）**：平台只管"谁能访问 + 谁是管理员"；细粒度在服务侧；管理入口深链跳 `service.admin_page_url`，管理员由平台统一提供。

#### Scenario: RBAC 模式注入角色
- **WHEN** RBAC 模式服务放行用户，且用户绑定含 `role_id`
- **THEN** JWT 与 `X-Svc-Roles` 携带该角色的 `perm_bits`

#### Scenario: 委派模式仅注入身份
- **WHEN** delegate 模式服务放行用户
- **THEN** 仅注入身份，不注入细粒度角色；管理操作深链跳 `admin_page_url`

### Requirement: 平台托管角色模型
RBAC 模式下，平台 MUST 提供标准角色语义：`owner`、`manage`（可管理）、`edit`（可改动）、`view`（可查看），映射到 `role.perm_bits`。角色作用域 MUST 支持两种场景：
- **一级（service 级）**：如 agent 管理，角色直接作用于整个服务。
- **二级（资源级）**：如知识库，不同知识库可设不同角色。二级场景下服务 MUST 向平台提供资源列表（`resource_id` + 资源名称），资源请求 MUST 在 query 参数中携带 `resource_id`；`access_binding` 通过可空 `resource_id` 区分作用域。

#### Scenario: 一级角色（agent 管理）
- **WHEN** 服务声明为一级作用域，用户被分配 `manage` 角色
- **THEN** 该角色作用于整个服务，`access_binding.resource_id` 为空

#### Scenario: 二级角色（知识库）
- **WHEN** 服务声明为二级作用域，用户对知识库 kb-1 被分配 `edit`、对 kb-2 被分配 `view`
- **THEN** 存在两条 `access_binding`（`resource_id`=kb-1/kb-2），各自携带对应 `role_id`

#### Scenario: 资源请求必须带 resource_id
- **WHEN** 二级作用域服务收到未在 query 携带 `resource_id` 的资源请求
- **THEN** 门禁无法定位资源级绑定，按无权限处理

### Requirement: 服务提供资源列表
二级作用域服务 MUST 向控制面提供资源列表接口或注册资源清单，每项含 `resource_id` + 资源名称，供平台在分配角色时选择资源。

#### Scenario: 拉取资源列表
- **WHEN** 管理员在平台为二级服务分配角色
- **THEN** 平台展示该服务的资源列表（id + 名称）供选择

