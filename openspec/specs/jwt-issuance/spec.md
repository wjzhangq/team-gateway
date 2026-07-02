# jwt-issuance Specification

## Purpose
TBD - created by archiving change caddy-sso-gateway. Update Purpose after archive.
## Requirements
### Requirement: 网关签发短时 JWT
放行时，控制面 MUST 签发短时 JWT 作为后端的安全边界（后端可被绕过，故 JWT 本身即边界，而非网络隔离）。算法 MUST 为 RS256 或 ES256。令牌 MUST 包含：`sub`（用户）、`aud`（目标服务 ID）、`roles`/`scopes`、`request-id`、`iat`、`exp`（短时，建议 ≤ 5 分钟）。`aud` MUST 绑定目标服务，防 A 服务令牌被拿去打 B 服务。

#### Scenario: 签发绑定 aud 的令牌
- **WHEN** 用户放行访问服务 svc-a
- **THEN** 签发的 JWT 其 `aud` 等于 svc-a 的服务 ID，且 `exp` 为短时

#### Scenario: 令牌不可跨服务
- **WHEN** 后端 svc-b 收到 `aud=svc-a` 的令牌
- **THEN** svc-b 验签时因 `aud` 不匹配而拒绝

### Requirement: JWKS 公钥集端点
控制面 MUST 提供 `GET /team/jwks`，返回标准 JWKS（JSON Web Key Set），供后端离线验签。该端点 MUST NOT 挂 forward_auth。密钥轮换时 JWKS MUST 通过 `kid` 同时暴露新旧公钥，保证轮换期间旧令牌仍可验签。

#### Scenario: 拉取公钥集
- **WHEN** 后端 GET `/team/jwks`
- **THEN** 返回标准 JWKS JSON，含当前签名密钥的公钥与 `kid`

#### Scenario: 轮换期间双密钥
- **WHEN** 签名密钥正在轮换
- **THEN** JWKS 同时包含新旧 `kid`，旧令牌仍可验签直至过期

### Requirement: 后端离线验签契约
后端 MUST 能仅凭 JWKS 离线完成验签：校验签名（用 `kid` 选公钥）、`aud`=自身服务 ID、`exp` 未过期。仅当需要即时吊销时，后端 MAY 回调控制面确认端点 `GET /team/introspect?token=...`（或等价确认接口），返回令牌是否仍有效。

#### Scenario: 离线验签通过
- **WHEN** 后端收到签名有效、`aud` 匹配、未过期的 JWT
- **THEN** 后端仅凭 JWKS 即可判定放行，无需回调控制面

#### Scenario: 即时吊销确认
- **WHEN** 后端需要即时吊销校验
- **THEN** 后端回调控制面确认端点，控制面返回该令牌当前有效性

