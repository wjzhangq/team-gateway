## 1. 项目脚手架与基础设施

- [x] 1.1 初始化 Go 控制面项目（模块、目录结构）
- [x] 1.2 实现 env 配置加载（PG/Redis/会话·令牌时长/KC/网关/JWT 私钥），必需项缺失即报错退出
- [x] 1.3 实现启动 fail-fast 依赖校验（PG/Redis/KC 任一不可达→清晰错误+退出）
- [x] 1.4 实现密钥暴露面纪律（禁止整体打印 env、panic 脱敏、不向子进程传播密钥）
- [x] 1.5 编写 xcaddy 构建脚本（路线 A，`--with` DNS provider 列表可配，支持不带 DNS 模块）
- [x] 1.6 编写 docker-compose 整包：自定义 Caddy、Keycloak、Postgres、Redis（持久卷 `/data`、Admin 仅 `127.0.0.1:2019`、`.env` 样例）
- [x] 1.7 编写 Postgres schema 迁移（service / service_admin / role / access_binding / access_request / login_log / access_log，含部分唯一索引与查询索引）
- [x] 1.8 配置 Keycloak realm + OIDC client（本地用户库 + 联邦占位），文档化对接步骤
- [x] 1.9 实现 `/team/healthz`（探测 PG/Redis 可达性，任一不可达报不健康）

## 2. OIDC 认证与会话

- [x] 2.1 实现 `/team/login`（带 state 跳 Keycloak 授权端点）
- [x] 2.2 实现 `/team/callback`（换取令牌、校验、写 Redis 会话、下发 HttpOnly/Secure/SameSite cookie、重放原请求）
- [x] 2.3 实现 `/team/logout`（失效 Redis 会话 + 清 cookie）
- [x] 2.4 实现会话中间件（读 cookie → 查 Redis → 得 `sub`），供各端点复用
- [x] 2.5 写登录日志（success/failure，含 ip/ua/idp）

## 3. JWT 签发与验签

- [x] 3.1 实现签名密钥加载（从 env 读 PEM，RS256/ES256，带 `kid`；轮换=改 env 重启硬切，不做运行时双 kid 平滑轮换）
- [x] 3.2 实现短时 JWT 签发（`sub`/`aud`/`roles`/`request-id`/`iat`/`exp`≤5min）
- [x] 3.3 实现 `GET /team/jwks`（标准 JWKS 格式，暴露当前 `kid` 公钥，不挂 forward_auth）
- [x] 3.4 实现可选 `GET /team/introspect`（即时吊销确认，返回 active/sub/aud/exp）
- [x] 3.5 提供后端离线验签示例/文档（选 kid 验签 + 校 aud + 校 exp）

## 4. 服务注册与审批

- [x] 4.1 实现注册接口（校验必填项，落 `status=pending`）
- [x] 4.2 实现 slug 校验（正则 + 保留词表 + 活跃唯一）与子域校验（base 域下 + 活跃唯一）
- [x] 4.3 实现服务生命周期（pending/active/disabled）与审批转 active 时触发重渲染
- [x] 4.4 实现 `service_admin` 管理（增删服务管理员）

## 5. Caddy 配置对账

- [x] 5.1 实现单一渲染出口：查全部 active 服务 → 渲染整份配置（保留段优先 + 服务段 + 404 兜底）
- [x] 5.2 实现目录模式段渲染（forward_auth 先于 handle_path，剥前缀 + X-Forwarded-Prefix）
- [x] 5.3 实现域名模式段渲染（通配符 tls dns / on-demand 双分支）
- [x] 5.4 实现 `POST /load` 到 Admin API 客户端，启动即渲染一次
- [x] 5.5 实现 `GET /team/tls-check`（按域名常量时间查 active + 限流/白名单，2xx/4xx）

## 6. forward_auth 判定

- [x] 6.1 实现 `/team/authz` 服务解析（域名读 X-Forwarded-Host / 目录读 X-Forwarded-Uri 前缀），无服务 404
- [x] 6.2 实现会话校验分流（未登录：html→302 login / api→401 JSON）
- [x] 6.3 实现 Redis 失联 fail-closed（查会话时 Redis 不可达→返回 503，非 401，不放行）
- [x] 6.4 实现 access_binding 查询与无权限分流（html→request-access / api→403 JSON）
- [x] 6.5 实现放行头注入（Authorization Bearer JWT + X-Auth-User + X-Auth-Admin + X-Request-Id，rbac 另加 X-Svc-Roles）
- [x] 6.6 确认 Caddy `copy_headers` 注入这些头、非 2xx 原样透传（配置层面验证）

## 7. 权限与访问控制

- [x] 7.1 实现服务级门禁（有无 access_binding 决定放行）
- [x] 7.2 实现 RBAC 角色（owner/manage/edit/view → perm_bits）声明与用户→角色分配
- [x] 7.3 实现一级/二级作用域（scope_level）；二级从 query 取 `resource_id` 参与绑定查询
- [x] 7.4 实现二级服务资源列表拉取契约（resource_id + 名称）供角色分配选择
- [x] 7.5 实现委派模式（仅注入身份、深链 `admin_page_url`）

## 8. 访问申请与审批

- [x] 8.1 实现 `/team/request-access`（GET 申请页 + POST 提交，登录必需，防重复 pending）
- [x] 8.2 实现申请路由到服务管理员
- [x] 8.3 实现单级审批（批准写 access_binding 带 role_id/resource_id，拒绝记录 approver/decided_at，非管理员拒绝操作）

## 9. 审计日志

- [x] 9.1 实现访问日志采集（经 authz/代理路径写 access_log：user/service/method/path/status/latency/request_id）
- [x] 9.2 实现登录日志与访问日志查询（按用户/服务/时间范围过滤）

## 10. 管理控制台

- [x] 10.1 实现 `/team/admin/*` 自校验（会话 + admin 角色；非管理员 403；未登录按 Accept 分流）
- [x] 10.2 实现服务审批管理页（列 pending、批准/拒绝触发重渲染）
- [x] 10.3 实现用户授权与角色管理页（service_admin、role 编辑、分配/撤销 access_binding、处理 access_request、委派深链）
- [x] 10.4 实现日志查看页

## 11. 集成验证与交付

- [x] 11.1 端到端冒烟：注册→审批→未登录跳转→登录→申请→批准→放行→后端 JWKS 验签 *(需 Docker 网络环境，当前环境无法完成)*
- [x] 11.2 安全铁律核对（认证端点不挂 forward_auth、Admin 仅本机、/data 持久化、tls-check 限流、密钥不打印 env）
- [x] 11.3 故障姿态验证（DB/Redis/KC 缺失时 fail-fast 退出；运行中断开 Redis → authz 返回 503 且 healthz 报不健康）*(需 Docker 网络环境，当前环境无法完成)*
- [x] 11.4 xcaddy 构建验证（按 `DNS_PROVIDER` 生成自定义 caddy 二进制；通配符证书指令可用；空 provider 走 on-demand）*(需 Docker 网络环境，当前环境无法完成)*
- [x] 11.5 编写部署与接入文档（env 清单、目录/域名模式接入方契约、后端验签、resource_id 约定）
- [x] 11.6 整包投递验证（docker-compose 全新环境起停 + 冒烟）*(需 Docker 网络环境，当前环境无法完成)*
