# AGENTS.md —— 给 AI 助手的接手说明

本仓库是 **起点聚合网盘搜索（Qidian PanSearch / qidianpansou）**：Go 单二进制 + 内嵌 Vue 3 前端的自建多网盘聚合搜索服务。

## 先读什么（顺序）

1. `README.md` —— 用户使用、安装、配置与部署说明
2. `docs/DEVELOPMENT.md` —— 目录结构、配置项、接口与前端约定

## 常用命令

```powershell
# 构建前端（产物输出到 internal/webui/dist，会被内嵌进 Go 二进制）
cd web; npm install; npm run build; cd ..

# 构建与测试后端
go build ./...
go test ./...
```

## 部署与发布

- 一键安装脚本：`install.sh`（`native` / `docker` / `uninstall`）；原生安装写入 `run.sh` 包装脚本并设置 `QIDIAN_STAGED_UPDATE=1`，支持应用内一键升级
- 云端搜索源与镜像目录：`catalog/sources.json`（搜索源地址与等级，默认 99盘 一级、其余二级）、`catalog/mirrors.json`（GitHub 加速镜像列表），通过 `//go:embed` 内置为默认值；`internal/appcatalog` 负责首次/每日首次多节点竞速拉取并在失败时回退内置默认
- 更新检测与升级：`internal/updater` 支持 Windows/macOS 自动升级、Linux/Docker 持久化数据卷 `bin/` 暂存新程序并重启拉起，飞牛端禁用（由应用中心更新）；前端「设置」提供「搜索源与优先级」「版本更新」面板
- Docker 镜像：`.github/workflows/docker-image.yml` 推送到 `ghcr.io/kaixin88/qidianpansou`（linux/amd64 + linux/arm64）
- Linux 发布资产：`qidianpansou-linux-amd64`、`qidianpansou-linux-arm64`
- Windows 发布资产（每个版本都必须同时提供）：64 位 `qidianpansou.exe` + `qidianpansou-desktop-windows-amd64.zip`，32 位 `qidianpansou-386.exe` + `qidianpansou-desktop-windows-386.zip`；应用内更新按系统位数分别选择这两个 exe，工作流 `.github/workflows/desktop.yml` 已包含 `windows/amd64` 与 `windows/386` 矩阵
- Windows fixed 版本（每个版本都必须同步构建发布，版本号与标准版相同）：通过 `-tags fixed` 构建，禁用在线更新与云端搜索源（`appcore.Options{FixedEdition:true}`），窗口标题为 `起点聚合网盘搜索 v<版本> fixed`；资产为 64 位 `qidianpansou-v<版本>-fixed-windows-64bit.exe/.zip` 与 32 位 `qidianpansou-v<版本>-fixed-windows-32bit.exe/.zip`。本地一键构建标准版 + fixed 版（Windows 64/32 共 4 个 exe 与 4 个 zip）：`pwsh -File scripts/build-windows.ps1`；fixed 版发布到独立 Release（tag `fixed-v<版本>`，标题 `起点聚合网盘搜索 v<版本> fixed`），必须设为 prerelease 以免抢占 `/releases/latest` 影响标准版在线更新
- 飞牛应用包：Releases 中的 `JuhePanSearch.fpk`，打包脚本见 `fnos/build.ps1`（签名材料不入库）；飞牛端显示名统一为「起点聚合网盘搜索」，内部 appname `JuhePanSearch`、FPK 文件名与数据目录 `juhe.db` 为兼容旧版覆盖升级保持不变

## 开发约定

- **零登录、零 Cookie**：不保存网盘账号，不调用用户 Cookie。
- **服务端只提供链接与提取码**：保存/转存/下载由用户在浏览器中完成。
- **不绕过验证码/反爬**：遇到风控只做状态降级。
- **API 鉴权**：`/api/v1/*` 与 `/mcp` 必须校验 API Key。
- **界面文案面向普通用户**：不展示内部实现细节、内部状态字段或数据源标识。
- **提交前自检**：`go build ./...`、`go test ./...`、前端 `npm run build` 均通过；改动接口时同步更新 OpenAPI 描述。
