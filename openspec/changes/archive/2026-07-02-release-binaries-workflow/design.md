## Context

team-gateway 由两个二进制组成：caddy（数据面）和 control-plane（控制面）。目前没有自动化发布流程，每次交付现场需要手动构建。项目依赖全部为纯 Go（无 CGO），天然支持交叉编译。

## Goals / Non-Goals

**Goals:**
- 打 `v*` tag 时自动构建并发布到 GitHub Releases
- 单个 Linux runner 交叉编译 3 个目标平台，不启用 macOS runner（节省费用和时间）
- caddy 构建复用现有 `build/build-caddy.sh` 的逻辑

**Non-Goals:**
- Docker 镜像发布（另一个话题）
- 带 DNS provider 的 caddy 变体
- 签名/notarize（公证 macOS 二进制）

## Decisions

**D1: 交叉编译 vs 原生 runner 矩阵**

选择：单个 `ubuntu-latest` runner + `GOOS`/`GOARCH` 交叉编译全部平台。

理由：项目所有依赖（pgx/redis/oidc/jwt）均为纯 Go，`CGO_ENABLED=0` 即可。macOS runner 约是 Linux runner 计费的 10 倍，且 xcaddy 支持 `GOOS`/`GOARCH` 环境变量。

**D2: 复用 build-caddy.sh vs 内联 xcaddy 命令**

选择：在 workflow 中内联 xcaddy 命令（`xcaddy build $CADDY_VERSION --output ./caddy`），不直接调用 `build/build-caddy.sh`。

理由：shell 脚本在 `GOOS`/`GOARCH` 交叉编译场景下需要额外处理 output 路径和平台变量；workflow 矩阵里直接设环境变量更清晰可读，逻辑也更简单（空 provider = 无 `--with` 参数）。

**D3: 打包结构**

每个平台产物为 `team-gateway_<os>_<arch>.tar.gz`，内含：
```
team-gateway_linux_amd64/
├── caddy
├── control-plane
└── README.md（可选，指向部署文档）
```

**D4: Release 创建方式**

使用 `softprops/action-gh-release`（社区最广泛使用的 release action），配合 `GITHUB_TOKEN`（默认权限，repo Settings 无需额外配置）。

## Risks / Trade-offs

- **xcaddy 构建慢**：xcaddy 会下载 caddy 源码和模块，冷启动较慢（2-5 分钟/平台）。缓解：Go module cache 用 `actions/cache` 缓存。
- **go 1.25 工具链**：go.mod 声明 `go 1.25.0`，需确认 `actions/setup-go` 支持该版本（截至 2026 年应支持）。
- **darwin/arm64 二进制无法验证**：Linux runner 交叉编译出的 darwin/arm64 二进制无法在 CI 中实际运行测试，只能校验构建成功和文件大小。
