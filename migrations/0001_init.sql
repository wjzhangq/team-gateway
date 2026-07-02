-- team-gateway control plane schema (design D6)
-- 用户主体来自 Keycloak，用 sub 关联；控制面不存密码。

BEGIN;

-- 服务注册表（唯一事实源）
CREATE TABLE IF NOT EXISTS service (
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
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- 仅 active 服务内 (mode, match_key) 唯一
CREATE UNIQUE INDEX IF NOT EXISTS uq_service_active_key
  ON service (mode, match_key) WHERE status = 'active';

CREATE TABLE IF NOT EXISTS service_admin (
  service_id  BIGINT NOT NULL REFERENCES service(id) ON DELETE CASCADE,
  user_sub    TEXT NOT NULL,
  PRIMARY KEY (service_id, user_sub)
);

-- 角色（仅 rbac 模式）
CREATE TABLE IF NOT EXISTS role (
  id          BIGSERIAL PRIMARY KEY,
  service_id  BIGINT NOT NULL REFERENCES service(id) ON DELETE CASCADE,
  name        TEXT NOT NULL,               -- owner/manage/edit/view 或自定义
  perm_bits   BIGINT NOT NULL DEFAULT 0,
  is_default  BOOLEAN NOT NULL DEFAULT false,
  UNIQUE (service_id, name)
);

-- 授权绑定（两模式判定链路一致都查这里）
CREATE TABLE IF NOT EXISTS access_binding (
  id          BIGSERIAL PRIMARY KEY,
  service_id  BIGINT NOT NULL REFERENCES service(id) ON DELETE CASCADE,
  user_sub    TEXT NOT NULL,
  role_id     BIGINT REFERENCES role(id),  -- 可空：委派模式或纯门禁
  resource_id TEXT,                         -- 可空：一级空，二级=资源
  granted_by  TEXT NOT NULL,
  granted_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at  TIMESTAMPTZ                   -- 可空=永久
);
CREATE INDEX IF NOT EXISTS ix_binding_lookup
  ON access_binding (service_id, user_sub, resource_id);

-- 访问申请（单级审批）
CREATE TABLE IF NOT EXISTS access_request (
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
CREATE UNIQUE INDEX IF NOT EXISTS uq_request_pending
  ON access_request (service_id, user_sub, COALESCE(resource_id,''))
  WHERE status = 'pending';

CREATE TABLE IF NOT EXISTS login_log (
  id        BIGSERIAL PRIMARY KEY,
  user_sub  TEXT,
  ts        TIMESTAMPTZ NOT NULL DEFAULT now(),
  ip        INET,
  ua        TEXT,
  idp       TEXT,
  result    TEXT NOT NULL CHECK (result IN ('success','failure'))
);
CREATE INDEX IF NOT EXISTS ix_login_log_user_ts ON login_log (user_sub, ts);

CREATE TABLE IF NOT EXISTS access_log (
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
CREATE INDEX IF NOT EXISTS ix_access_log_svc_ts ON access_log (service_id, ts);

COMMIT;
