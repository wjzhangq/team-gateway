## Why

目前 team-gateway 没有自动化发布流程，需要手动构建 caddy 和 control-plane 两个二进制并整合交付。打 tag 时应自动触发构建并发布到 GitHub Releases，让现场交付可以直接下载预构建产物。

## What Changes

- 新增 GitHub Actions workflow，监听 `v*` tag push 事件
- 在 Linux runner 上交叉编译全部目标平台（`CGO_ENABLED=0`，纯 Go 依赖）
- 用 xcaddy 构建无 DNS provider 的 caddy（on-demand TLS 模式，`/team/tls-check` 门禁）
- 用 `go build` 构建 control-plane
- 每个平台产物打包为 `team-gateway_<os>_<arch>.tar.gz`，附带 `checksums.txt`
- 自动创建 GitHub Release 并上传所有产物

## Capabilities

### New Capabilities

- `release-pipeline`: 打 tag 触发的 GitHub Actions 发布流水线——交叉编译 caddy 与 control-plane、打包 tar.gz、生成 checksums、创建 GitHub Release。

### Modified Capabilities

<!-- 无现有 spec 需修改 -->

## Impact

- **新增文件**: `.github/workflows/release.yml`
- **平台矩阵**: linux/amd64, linux/arm64, darwin/arm64（共 3 个）
- **caddy 构建**: 无 DNS provider（`DNS_PROVIDER` 为空），沿用 `build/build-caddy.sh` 逻辑
- **Go 版本**: 与 `go.mod` 中声明的版本对齐（当前 go 1.25.0）
- **xcaddy 版本**: 与 `build/build-caddy.sh` 中的 `CADDY_VERSION=v2.8.4` 对齐
- **依赖**: 需在 repo Settings 中确认 `GITHUB_TOKEN` 有 `contents: write` 权限（默认具备）
