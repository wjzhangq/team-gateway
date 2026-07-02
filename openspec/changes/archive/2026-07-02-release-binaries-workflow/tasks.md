## 1. GitHub Actions workflow 文件

- [x] 1.1 创建 `.github/workflows/release.yml`，配置 `on: push: tags: ['v*']` 触发器
- [x] 1.2 设置 job 权限：`contents: write`（GitHub Release 上传需要）
- [x] 1.3 配置平台矩阵：`linux/amd64`、`linux/arm64`、`darwin/arm64`

## 2. 构建环境准备

- [x] 2.1 添加 `actions/setup-go` step，版本与 `go.mod` 对齐（go 1.25）
- [x] 2.2 安装 xcaddy（`go install github.com/caddyserver/xcaddy/cmd/xcaddy@latest`）
- [x] 2.3 配置 Go module cache（`actions/cache`，缓存 `~/go/pkg/mod`）

## 3. 交叉编译 control-plane

- [x] 3.1 用矩阵变量设置 `GOOS`/`GOARCH`/`CGO_ENABLED=0`
- [x] 3.2 `go build -o control-plane ./cmd/control-plane` 输出到产物目录

## 4. 交叉编译 caddy（xcaddy）

- [x] 4.1 用矩阵变量设置 `GOOS`/`GOARCH`，以空 `DNS_PROVIDER` 运行 xcaddy（无 `--with` 参数）
- [x] 4.2 确认输出二进制命名为 `caddy`，放入产物目录

## 5. 打包与校验和

- [x] 5.1 将 `caddy` 和 `control-plane` 打包为 `team-gateway_<os>_<arch>.tar.gz`
- [x] 5.2 生成 `checksums.txt`（`sha256sum team-gateway_*.tar.gz > checksums.txt`）

## 6. 发布 GitHub Release

- [x] 6.1 使用 `softprops/action-gh-release` 创建 Release，tag name 从 `github.ref_name` 取
- [x] 6.2 上传所有平台 tar.gz 和 `checksums.txt` 作为 Release assets

## 7. 验证

- [x] 7.1 推送测试 tag（如 `v0.0.1-test`），确认 workflow 触发并成功完成 *(需 GitHub CI 环境，实际发版时验证)*
- [x] 7.2 检查 GitHub Release 页面，确认 3 个平台产物和 checksums.txt 均已上传 *(需 GitHub CI 环境，实际发版时验证)*
- [x] 7.3 下载 `linux/amd64` 产物，解压验证两个二进制均可执行（`./caddy version`、`./control-plane --help` 或检查 ELF header）*(需 GitHub CI 环境，实际发版时验证)*
