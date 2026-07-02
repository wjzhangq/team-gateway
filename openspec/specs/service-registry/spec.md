# service-registry Specification

## Purpose
TBD - created by archiving change caddy-sso-gateway. Update Purpose after archive.
## Requirements
### Requirement: 服务注册申请
控制面 SHALL 提供服务注册接口，接入方提交注册项后进入 `pending` 状态等待审批。业务容器 MUST NOT 自带 label 自行接入；控制面为路由与权限的唯一事实源。

注册项 MUST 包含：`name`、`mode`（`path` / `domain`）、`match_key`（目录 slug 或子域）、`upstream_url`、`perm_mode`（`rbac` / `delegate`）、`owner_sub`；MAY 包含 `admin_page_url`（委派模式）、`backend_kind`（预留，默认 `http`）。

#### Scenario: 提交合法注册申请
- **WHEN** 接入方提交含全部必填项的注册申请
- **THEN** 控制面创建一条 `status=pending` 的 `service` 记录并返回其 id，尚不下发到 Caddy

#### Scenario: 缺少必填项
- **WHEN** 提交的注册项缺少 `mode`、`match_key` 或 `upstream_url`
- **THEN** 控制面返回 400 并说明缺失字段，不创建记录

### Requirement: 目录 slug 校验
目录模式（`mode=path`）的 `match_key` 作为 slug，MUST 匹配 `^[a-z][a-z0-9-]{1,30}$`，MUST NOT 等于保留段 `team`，MUST NOT 命中保留词表（至少含 `api`、`static`、`admin`），且在**活跃服务**内唯一。

#### Scenario: 合法 slug
- **WHEN** 提交 slug `svc-a`
- **THEN** 校验通过

#### Scenario: slug 命中保留词或已占用
- **WHEN** 提交 slug 为 `team`、`admin` 或已被某活跃服务占用的值
- **THEN** 控制面拒绝并返回冲突原因

#### Scenario: slug 不符合格式
- **WHEN** 提交 slug 含大写、下划线或首字符为数字
- **THEN** 控制面拒绝并返回格式要求

### Requirement: 子域校验
域名模式（`mode=domain`）的 `match_key` 作为子域，MUST 位于配置的 base 域之下，且在活跃服务内唯一。

#### Scenario: 合法子域
- **WHEN** base 域为 `apps.example.com` 且提交子域 `svc-a.apps.example.com`
- **THEN** 校验通过

#### Scenario: 越界或重复子域
- **WHEN** 提交子域不在 base 域下，或与已有活跃服务重复
- **THEN** 控制面拒绝并返回原因

### Requirement: 服务生命周期
每个 `service` MUST 有 `status`（`pending` / `active` / `disabled`）。仅 `active` 服务参与 Caddy 配置渲染与 `/team/tls-check` 放行。审批通过时占位落库（§服务占用），下线/改配时改状态后触发全量重渲染。

#### Scenario: 审批通过转 active
- **WHEN** 管理员批准一条 `pending` 服务
- **THEN** 其 `status` 变为 `active`，并触发一次整份 Caddy 配置重渲染与下发

#### Scenario: 下线服务
- **WHEN** 管理员将某 `active` 服务置为 `disabled`
- **THEN** 其路由从下一次渲染中移除，且 `/team/tls-check` 不再为其子域放行

