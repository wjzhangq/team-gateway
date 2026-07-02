## Context

内部多服务各自实现登录与权限，重复、不一致、无法统一审计。本设计落地 `caddy-gateway-design.md` 的方案：**Caddy 数据面 + Keycloak 身份源 + 自研 Go 控制面**，控制面为路由/权限的唯一事实源。约束：开源可商用可再分发（Apache/MIT，避开 AGPL/BSL/SSPL）、企业内部规模不大、需整包投递客户现场。

本文档在原设计基础上补齐所有 TODO：后端身份头、验签接口、RBAC 数据结构、平台托管角色语义、完整数据模型。原设计 §1–§11 的路由/配置/安全铁律为既定约束，不再重复论证。

## Goals / Non-Goals

**Goals:**
- 单点登录：登录经 Keycloak OIDC，会话 Redis + cookie。
- 服务注册 + 单级审批接入，控制面渲染整份 Caddyfile → `POST /load` 对账。
- forward_auth 判定 + Accept 分流 + 短时 JWT（`aud` 绑服务）+ JWKS 离线验签。
- 双权限模式（RBAC 托管角色/权限位/资源级、委派深链）。
- 完整登录日志 + 经网关访问日志。

**Non-Goals:**
- 不上 OPA/Casbin 策略引擎（服务级 + 角色级足够，资源级用可空 `resource_id` 表达）。
- 不上 ClickHouse（Postgres 足够）。
- 不做响应体改写（目录模式要求接入方路径感知/相对路径）。
- 不承诺捕获绕过网关的直连流量（接受盲区，业务级日志服务自报）。
- 判定热路径**保持** `forward_auth` over HTTP，不把判定逻辑内联成 Caddy 插件（那是后续架构变更，路线 B）。本变更的 xcaddy 仅用于**打包第三方模块**（路线 A，见 D9）。
- 不做运行时"双 kid 平滑轮换"：密钥来自 env（D10），轮换 = 改 env 重启硬切 + 短 `exp` 兜底。

## Decisions

### D1: 控制面为唯一渲染出口，全量渲染 + `POST /load`
注册表变更/启动 → 查全部 active 服务 → 渲染整份配置 → `POST 127.0.0.1:2019/load`。**不做单条 patch，不用 autosave 当事实源**。理由：全量声明式天然幂等、重启安全、与事件驱动同路径。备选（Admin API 增量 patch）被否，因状态漂移难对账。

### D2: JWT 是安全边界，非网络隔离
后端可被绕过，故短时 JWT（RS256/ES256，`aud`=服务 ID，`exp`≤5min）本身即边界。后端优先离线验签（拉 JWKS）；需即时吊销再回调 `/team/introspect`。`aud` 绑服务防令牌跨服务盗用。

### D3: 后端身份头（解决 TODO §1.2）
放行时 `/team/authz` 除 `Authorization: Bearer <JWT>` 外，注入明文头供后端快速读取：
- `X-Auth-User`: 用户 `sub`
- `X-Auth-Admin`: `true`/`false`（平台管理员或该服务管理员）
- `X-Svc-Roles`: RBAC 模式下角色名/权限位（委派模式不注入）
- `X-Request-Id`: 请求追踪 ID

明文头便于后端快速消费；不信任明文头的后端仍应验 JWT（明文头可被绕过网关伪造，JWT 不能）。

### D4: 验签接口（解决 TODO §1.4）
- `GET /team/jwks`：标准 JWKS，含当前签名公钥 + `kid`。格式支持多 `kid`，但密钥来自 env（D10），同一时刻通常只有一把；轮换靠改 env 重启硬切，非运行时平滑轮换。
- `GET /team/introspect?token=...`：可选即时吊销确认，返回 `{active: bool, sub, aud, exp}`。
后端契约：用 `kid` 选公钥验签 + 校 `aud`=自身 + 校 `exp`，全部离线；仅吊销敏感场景才 introspect。

### D5: 平台托管角色语义（解决 TODO §3.2）
RBAC 标准角色映射到 `perm_bits`（bitmask，bigint）：

| 角色 | 语义 | 建议 perm_bits |
|---|---|---|
| `view` | 可查看 | `0b0001` (1) |
| `edit` | 可改动 | `0b0011` (3, 含 view) |
| `manage` | 可管理 | `0b0111` (7, 含 edit) |
| `owner` | 拥有者 | `0b1111` (15, 全部) |

两种作用域场景：
- **一级（service 级）**：如 **agent 管理**。角色作用于整个服务，`access_binding.resource_id` 为空。
- **二级（资源级）**：如**知识库**，不同知识库设不同角色。服务提供资源列表（`resource_id` + 名称），资源请求 MUST 在 query 带 `resource_id`；`access_binding.resource_id` 非空。

`service.scope_level`（1/2）声明服务作用域。二级服务额外实现资源列表接口。

### D6: 数据模型（解决 TODO：完整数据结构）
用户主体来自 Keycloak，用 `sub` 关联，控制面不存密码。Postgres schema：

```sql
-- 服务注册表（唯一事实源）
CREATE TABLE service (
  id            BIGSERIAL PRIMARY KEY,
  name          TEXT NOT NULL,
  mode          TEXT NOT NULL CHECK (mode IN ('path','domain')),
  match_key     TEXT NOT NULL,              -- slug 或子域
  upstream_url  TEXT NOT NULL,
  backend_kind  TEXT NOT NULL DEFAULT 'http',
  perm_mode     TEXT NOT NULL CHECK (perm_mode IN ('rbac','delegate')),
  scope_level   SMALLINT NOT NULL DEFAULT 1 CHECK (scope_level IN (1,2)),
  admin_page_url TEXT,                       -- 委派模式深链
  status        TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','active','disabled')),
  owner_sub     TEXT NOT NULL,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  -- 活跃服务内 match_key 唯一
  UNIQUE (mode, match_key) WHERE status = 'active'  -- 见下方部分索引说明
);
-- Postgres 用部分唯一索引实现"仅 active 唯一"：
CREATE UNIQUE INDEX uq_service_active_key
  ON service (mode, match_key) WHERE status = 'active';

CREATE TABLE service_admin (
  service_id  BIGINT NOT NULL REFERENCES service(id) ON DELETE CASCADE,
  user_sub    TEXT NOT NULL,
  PRIMARY KEY (service_id, user_sub)
);

-- 角色（仅 rbac 模式）
CREATE TABLE role (
  id          BIGSERIAL PRIMARY KEY,
  service_id  BIGINT NOT NULL REFERENCES service(id) ON DELETE CASCADE,
  name        TEXT NOT NULL,               -- owner/manage/edit/view 或自定义
  perm_bits   BIGINT NOT NULL DEFAULT 0,
  is_default  BOOLEAN NOT NULL DEFAULT false,
  UNIQUE (service_id, name)
);

-- 授权绑定（两模式判定链路一致都查这里）
CREATE TABLE access_binding (
  id          BIGSERIAL PRIMARY KEY,
  service_id  BIGINT NOT NULL REFERENCES service(id) ON DELETE CASCADE,
  user_sub    TEXT NOT NULL,
  role_id     BIGINT REFERENCES role(id),  -- 可空：委派模式或纯门禁
  resource_id TEXT,                         -- 可空：一级空，二级=资源
  granted_by  TEXT NOT NULL,
  granted_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at  TIMESTAMPTZ                   -- 可空=永久
);
CREATE INDEX ix_binding_lookup ON access_binding (service_id, user_sub, resource_id);

-- 访问申请（单级审批）
CREATE TABLE access_request (
  id          BIGSERIAL PRIMARY KEY,
  service_id  BIGINT NOT NULL REFERENCES service(id) ON DELETE CASCADE,
  user_sub    TEXT NOT NULL,
  resource_id TEXT,
  reason      TEXT,
  status      TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','approved','rejected')),
  approver_sub TEXT,
  decided_at  TIMESTAMPTZ,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- 同一 (service,user,resource) 仅允许一条 pending
CREATE UNIQUE INDEX uq_request_pending
  ON access_request (service_id, user_sub, COALESCE(resource_id,''))
  WHERE status = 'pending';

CREATE TABLE login_log (
  id        BIGSERIAL PRIMARY KEY,
  user_sub  TEXT,
  ts        TIMESTAMPTZ NOT NULL DEFAULT now(),
  ip        INET,
  ua        TEXT,
  idp       TEXT,
  result    TEXT NOT NULL CHECK (result IN ('success','failure'))
);

CREATE TABLE access_log (
  id          BIGSERIAL PRIMARY KEY,
  ts          TIMESTAMPTZ NOT NULL DEFAULT now(),
  user_sub    TEXT,
  service_id  BIGINT,
  method      TEXT,
  path        TEXT,
  status      INT,
  latency_ms  INT,
  request_id  TEXT
);
CREATE INDEX ix_access_log_svc_ts ON access_log (service_id, ts);
```

### D7: 判定链路（一致，模式差异仅在注入）
```
/team/authz:
  解析服务(域名读 X-Forwarded-Host / 目录读 X-Forwarded-Uri 前缀)
  → 无 active 服务 → 404
  → 校验会话(Redis) → 未登录: html→302 login / api→401
  → 查 access_binding(service_id,user_sub[,resource_id]) → 无绑定: html→request-access / api→403
  → 放行: 签 JWT(aud=service) + 注入 X-Auth-User/X-Auth-Admin/X-Request-Id
          + rbac 模式另注入 X-Svc-Roles(perm_bits)
```
二级服务：从 query 取 `resource_id` 参与绑定查询。

### D8: 组件与交付
Go 控制面单二进制 + Caddy 单二进制 + Keycloak + Postgres + Redis，docker-compose 整包投递。Caddy Admin 仅 `127.0.0.1:2019`；`/data` 持久卷；`/team/tls-check` 常量时间查 + 限流。

### D9: xcaddy 构建策略（路线 A，解决交付缺口）
现场投递需要一个**可运行的自定义 Caddy 二进制**。stock Caddy 不含 DNS provider 模块，而**域名模式的通配符证书**（`tls { dns <provider> ... }`）依赖它——stock caddy 遇到 `dns cloudflare` 指令会启动即报 unknown directive。因此用 xcaddy 把所需模块编进去：

```
xcaddy build \
  --with github.com/caddy-dns/<provider>   # 通配符证书需要，按现场选
  # 其它按需模块
```

- **`--with` 列表可配**：现场用哪个 DNS provider 不确定（Cloudflare/阿里/或拿不到 DNS API）。构建脚本从变量读 provider 列表，不写死；拿不到 DNS API 时可完全不带 DNS 模块，走目录模式 + on-demand TLS（此时 stock caddy 亦可）。
- **边界**：xcaddy 只打包模块，**不改判定架构**。`/team/authz` 仍是控制面 HTTP 端点，Caddy 经 `forward_auth` 回调——不把鉴权逻辑做成进程内插件（那是路线 B，非本变更）。
- 产物随 docker-compose 一起投递：自定义 caddy 镜像 + 控制面镜像 + KC/PG/Redis。

### D10: 运行时配置契约（解决 TODO：DB/Redis 配置）
配置全部经 **env 变量**（现场投递友好，compose `.env` 一处改），业务策略仍在 Postgres（服务注册、保留词、RBAC）。**不引入配置文件层、不引入 `signing_key` 表**。

env 清单（名称示意）：

| 类别 | 变量 | 说明 |
|---|---|---|
| Postgres | `PG_HOST` `PG_PORT` `PG_DB` `PG_USER` `PG_PASSWORD` | DSN 组件；连接池大小/超时可选带默认 |
| Redis | `REDIS_ADDR` `REDIS_PASSWORD` `REDIS_DB` | 会话存储 |
| 会话/令牌 | `SESSION_TTL` `JWT_EXP`(≤5m) | 时长策略 |
| Keycloak | `KC_ISSUER` `KC_CLIENT_ID` `KC_CLIENT_SECRET` `KC_REDIRECT_URI` | OIDC 对接（`redirect_uri` = /team/callback 公网地址） |
| 网关 | `BASE_DOMAIN` `RESERVED_PREFIX`(默认 team) `CADDY_ADMIN`(默认 127.0.0.1:2019) `DNS_PROVIDER`(空=on-demand) | 判定与渲染 |
| 密钥 | `JWT_SIGNING_KEY`（PEM，base64 或转义换行） | 签名私钥，静态 |

启动策略与安全纪律：
- **fail-fast**：启动时 DB/Redis/KC 任一连不上 → 打印清晰错误并**退出**，不带病启动（现场排障友好）。
- **密钥进 env 的护栏**：程序内**禁止整体打印 env**；panic handler 脱敏；不向子进程无谓传播密钥 env。这是"密钥进 env"暴露面（`docker inspect`、`/proc/<pid>/environ`）的补偿控制。
- **Redis 运行中失联**：`/team/authz` 无法查会话时返回 **503**（非 401）——语义是"网关暂不可用"，避免把用户赶去同样依赖 Redis 的登录流造成雪崩；安全姿态 **fail-closed**（故障时不放行）。可用性靠部署冗余（§1.7 Redis 副本）保，不在应用层降级放行。
- **健康检查**：`/team/healthz` 探测 DB/Redis 可达性，任一不可达报**不健康**，让编排层摘流量/告警。

## Risks / Trade-offs

- [明文身份头可被伪造] → 头仅经网关注入，后端对安全敏感操作必须验 JWT，不能只信 `X-Auth-*`。
- [后端绕过网关直连] → 接受审计盲区；JWT 作边界保证即使直连也需有效令牌；网络层建议仅允许网关访问上游。
- [全量渲染在服务数很大时变慢] → 规模不大前提成立；必要时缓存渲染结果、仅 diff 后 load。
- [on-demand TLS 被刷签] → `/team/tls-check` 常量时间 + 限流 + 仅 active 域放行。
- [证书未持久化撞 LE 限流] → `/data` 强制持久卷，部署校验项。
- [Keycloak 单点] → 单实例带副本；登录不可用时已建会话仍可用（Redis 会话独立于 IdP 在线）。
- [JWT 无法即时吊销] → 短时 `exp` 兜底；敏感场景用 `/team/introspect`。
- [Redis 单点，挂则鉴权瘫] → `/team/authz` fail-closed 返回 503（非 401，避免雪崩至同依赖 Redis 的登录流）；靠 Redis 副本（§1.7）保可用，不在应用层降级放行。
- [密钥进 env 暴露面（`docker inspect`/`/proc`）] → 程序内禁止整体打印 env、panic 脱敏、不向子进程无谓传播；接受此暴露面换取现场部署简单（单处 `.env`）。
- [DNS provider 现场不确定] → xcaddy `--with` 列表可配；拿不到 DNS API 则不带 DNS 模块，走目录模式 + on-demand TLS。

## Migration Plan

首次引入，无存量迁移。部署步骤：
1. **构建自定义 Caddy**：`xcaddy build --with <按现场 DNS provider>`（D9）；拿不到 DNS API 则不带 DNS 模块。产物打成镜像。
2. 起 Postgres/Redis/Keycloak，建 realm + OIDC client，跑 schema DDL。
3. 起控制面，经 **env**（D10）配 DB/Redis/KC/base 域/JWT 密钥/DNS provider；启动 fail-fast 校验依赖可达。
4. 起 Caddy，Admin 绑 `127.0.0.1:2019`，`/data` 挂持久卷；控制面启动即渲染 + `load`。
5. 冒烟：注册一个测试服务 → 审批 → 未登录跳转 → 登录 → 申请 → 批准 → 放行 → 后端验签。

回滚：控制面为无状态渲染器，回退二进制 + 重渲染即可；数据在 Postgres，DDL 变更走版本化 migration。

## Open Questions

- `/team/introspect` 是否首版就做，还是仅留 JWKS 离线验签（短 exp 兜底）？倾向首版仅 JWKS，introspect 按需。
- ~~密钥来源与轮换~~ **已定**：密钥进 env、静态、轮换=改 env 重启硬切（D10、Non-Goals）。
- ~~配置来源（env vs 文件）~~ **已定**：全 env，业务策略在 Postgres（D10）。
- ~~Redis 失联姿态~~ **已定**：fail-closed 返回 503，healthz 报不健康（D10）。
- ~~xcaddy 用途~~ **已定**：路线 A，仅打包 DNS 等模块，不改判定架构（D9）。
- 现场默认预编哪些 DNS provider（Cloudflare/阿里…），还是纯按单现场构建？
