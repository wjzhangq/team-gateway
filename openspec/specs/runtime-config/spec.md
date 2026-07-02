# runtime-config Specification

## Purpose
TBD - created by archiving change caddy-sso-gateway. Update Purpose after archive.
## Requirements
### Requirement: env 配置契约
控制面 MUST 从环境变量读取全部运行时配置，MUST NOT 依赖配置文件层。业务策略（服务注册、保留词、RBAC）仍存于 Postgres。配置 MUST 覆盖：Postgres 连接（host/port/db/user/password）、Redis（addr/password/db）、会话与令牌时长（session TTL、JWT exp ≤ 5 分钟）、Keycloak（issuer/client_id/client_secret/redirect_uri）、网关（base 域、保留前缀默认 `team`、Caddy Admin 地址默认 `127.0.0.1:2019`、DNS provider 可空）、JWT 签名私钥（PEM）。

#### Scenario: 完整配置启动
- **WHEN** 所有必需 env 变量就绪且格式合法
- **THEN** 控制面加载配置并正常启动

#### Scenario: 缺少必需配置
- **WHEN** 缺少某个必需 env 变量（如 Postgres 连接或 JWT 签名私钥）
- **THEN** 控制面打印指明缺失项的清晰错误并退出，不启动

### Requirement: 启动 fail-fast 依赖校验
控制面启动时 MUST 校验 Postgres、Redis、Keycloak（issuer 可达）连接；任一不可达 MUST 打印清晰错误并**退出**，MUST NOT 带病启动。

#### Scenario: 依赖就绪
- **WHEN** 启动时 Postgres/Redis/Keycloak 均可达
- **THEN** 控制面完成初始化（含首次 Caddy 渲染 + load）并对外服务

#### Scenario: 依赖不可达
- **WHEN** 启动时 Postgres 或 Redis 连不上
- **THEN** 控制面退出并输出指明哪个依赖不可达的错误

### Requirement: Redis 失联 fail-closed
运行期 Redis 不可达导致会话无法查询时，`/team/authz` MUST 返回 **503**（而非 401），语义为"网关暂不可用"。安全姿态 MUST 为 fail-closed：故障时 MUST NOT 放行任何请求。可用性由部署冗余（Redis 副本）保障，MUST NOT 在应用层降级放行。

#### Scenario: 运行期 Redis 失联
- **WHEN** 一个受保护请求到达 `/team/authz` 且此刻 Redis 不可达
- **THEN** 返回 503，不放行，不签发 JWT

#### Scenario: 不误导为未登录
- **WHEN** Redis 失联
- **THEN** 返回 503 而非 401，避免把用户导向同样依赖 Redis 的登录流

### Requirement: 健康检查依赖探测
`GET /team/healthz` MUST 探测 Postgres 与 Redis 可达性；任一不可达时 MUST 返回不健康状态（非 2xx），供编排层摘流量或告警。

#### Scenario: 全部健康
- **WHEN** Postgres 与 Redis 均可达
- **THEN** `/team/healthz` 返回 2xx 健康

#### Scenario: 依赖不可达
- **WHEN** Redis 或 Postgres 不可达
- **THEN** `/team/healthz` 返回非 2xx 不健康

### Requirement: 密钥暴露面纪律
由于密钥经 env 传入，控制面 MUST NOT 整体打印环境变量，panic / 错误处理 MUST 对密钥类值脱敏，且 MUST NOT 向子进程无谓传播密钥 env。

#### Scenario: 日志不泄露密钥
- **WHEN** 控制面记录启动信息或发生 panic
- **THEN** 输出中不包含 `PG_PASSWORD`、`KC_CLIENT_SECRET`、`JWT_SIGNING_KEY` 等密钥的明文值

### Requirement: xcaddy 自定义构建交付
交付 MUST 提供用 xcaddy 构建自定义 Caddy 二进制的构建流程（路线 A：仅打包 DNS provider 等第三方模块，不内联判定逻辑）。`--with` 模块列表 MUST 可配置，以适配现场不同 DNS provider；拿不到 DNS API 时 MUST 允许不带 DNS 模块、走目录模式 + on-demand TLS。构建产物 MUST 随 docker-compose 整包交付。

#### Scenario: 带 DNS provider 构建
- **WHEN** 现场提供某 DNS provider（如 cloudflare）
- **THEN** 构建脚本以 `--with github.com/caddy-dns/<provider>` 编出支持通配符证书的自定义 Caddy

#### Scenario: 无 DNS API 构建
- **WHEN** 现场拿不到 DNS API
- **THEN** 构建可不带 DNS 模块，部署走目录模式 + on-demand TLS（`/team/tls-check` 门禁）

#### Scenario: 判定架构不变
- **WHEN** 使用自定义 Caddy 二进制
- **THEN** `/team/authz` 仍为控制面 HTTP 端点，Caddy 经 `forward_auth` 回调，鉴权逻辑 MUST NOT 被编入 Caddy 进程内

