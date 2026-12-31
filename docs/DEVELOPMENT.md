# 起点聚合网盘搜索（Qidian PanSearch）· 开发文档

> 适合想了解代码结构、自行构建或参与维护的开发者。
> 用户使用与部署请先看 `README.md`。

---

## 1. 项目简介

起点聚合网盘搜索是一个可自建的多网盘聚合搜索服务：Go 单二进制内嵌 Vue 3 前端，对外提供 Web 界面、REST API、OpenAPI 与 MCP 接口。同一套后端和前端同时打包为 Windows / macOS 桌面应用（Wails v2）与飞牛 fnOS 原生应用包。

设计原则：

- 零登录、零 Cookie：不保存任何网盘账号，不调用用户 Cookie。
- 服务端只提供链接与提取码，保存/转存/下载由用户在浏览器中完成。
- 链接检测仅做匿名访问，不绕过验证码或反爬机制。
- `/api/v1/*` 与 `/mcp` 始终要求 API Key；桌面、Linux、Docker 等平台默认不启用管理密码，可在设置中自行开启或关闭。飞牛端默认启用管理密码保护，初始管理密码为 `123456`（不写入隐藏文件或日志，登录框和设置页有提示）：`GET /api/auth/status` 返回 `admin_password_enabled: true`、`authenticated: false`、`setup_required: false`，未登录时 `requireConsole` 会拒绝全部控制台/API 密钥/设置接口；打开应用和搜索资源无需密码，首次进入管理功能用初始密码登录后可在设置中修改（至少 8 位，同时包含字母和数字）；升级会清除旧版随机初始密码文件并恢复初始密码；若数据库密码哈希被清除，重启后同样恢复初始密码 `123456`。开启后首页搜索只读接口仍无需登录，API 密钥、收藏订阅、设置与管理接口必须登录；`/mcp` 另受 AI 调用开关控制（默认关闭），REST API 不受该开关影响；HTTP 默认仅监听 IPv4，IPv6 需在设置中显式开启。

---

## 2. 技术栈

- 后端：Go 1.26，单二进制，`CGO_ENABLED=0`
- 数据库：SQLite（`modernc.org/sqlite`，纯 Go）
- 常用依赖：`robfig/cron/v3`、`golang.org/x/net`、`golang.org/x/crypto`、`golang.org/x/text`
- 前端：Vue 3.5 + TypeScript + Vite 6 + Tailwind CSS v4，图标使用 `lucide-vue-next`
- 前端构建产物通过 `//go:embed` 内嵌进二进制（`internal/webui`）
- 桌面端：Wails v2.17.6（Windows 使用 WebView2，macOS 使用 WKWebView）

要求：Go 1.26+、Node 22+；构建桌面端还需安装 Wails CLI `v2.17.6`。

---

## 3. 目录结构

```
.
├─ catalog/                      # 云端可配置搜索源目录：sources.json（地址与等级）、mirrors.json（镜像节点），go:embed 为内置默认
├─ cmd/server/main.go            # 服务端入口（HTTP 监听、IPv6 管理、优雅退出）
├─ internal/
│  ├─ appcore/                   # 后端共享初始化（SQLite、鉴权、来源、调度），服务端与桌面端共用
│  ├─ config/                    # 环境变量读取
│  ├─ model/                     # 领域模型与常量
│  ├─ netutil/                   # HTTP 客户端（含代理）、URL 解析、平台识别
│  ├─ store/                     # SQLite：设置、API Key、插件配置、缓存、收藏
│  ├─ tokenizer/                 # 文本规范化与分词工具
│  ├─ appcatalog/                # 云端搜索源/镜像目录管理：首次与每日首次多节点竞速拉取、失败回退内置默认、用户等级覆盖
│  ├─ updater/                   # 更新检测与镜像加速下载升级（Windows/macOS 自动，Linux/Docker 持久化 bin 暂存，飞牛禁用）
│  ├─ source/                    # 搜索来源适配器（source 接口 + 各来源实现）
│  ├─ verifier/                  # 匿名链接检测
│  ├─ aggregator/                # 多来源结果汇总、去重、流式输出
│  ├─ subscription/              # 常用分享地址收藏与后台巡检
│  ├─ api/                       # 路由、中间件、OpenAPI、MCP、桌面会话头鉴权
│  └─ webui/                     # 内嵌前端产物（导出 Assets() 供桌面端复用）
├─ desktop/                      # Wails 桌面端入口、图标与打包配置（wails.json、build/）
├─ web/                          # Vue 前端源码
├─ deploy/                       # Dockerfile 与容器入口脚本
├─ fnos/                         # 飞牛 fnOS 应用包：package/ 包骨架，build.ps1 构建脚本
├─ docs/screenshots/             # README 界面截图
├─ .github/workflows/            # CI、GHCR 多架构镜像发布、Windows/macOS 桌面端构建
├─ install.sh                    # Linux 原生 / Docker 一键安装与卸载脚本
├─ docker-compose.yml
└─ .env.example
```

---

## 4. 运行时数据流

```
浏览器 / 外部 API
   │  REST 或 SSE（/api/v1/search/stream、/api/console/search/stream）
   ▼
api.Server ─► aggregator ─► internal/source 下的各搜索适配器（并发请求）
                  │
                  ├─ 结果汇总、去重
                  ├─ verifier 匿名检测候选链接
                  └─ SSE 事件：partial → link / progress → complete
```

- 搜索结果默认 `verify=stream`：候选链接逐条检测，检测通过的链接立即通过 SSE 返回前端；`invalid` / `unknown` / `unchecked` 的链接不会出现在结果里。
- 后台定时任务（cron）负责已收藏分享链接的巡检与内容变化识别。
- 外部来源的请求统一走 `internal/netutil` 的 HTTP 客户端（支持代理）与 `internal/store` 的查询缓存。

---

## 5. 配置项（环境变量）

| 变量 | 默认 | 说明 |
|---|---|---|
| `HOST` | `0.0.0.0` | 监听地址 |
| `PORT` | `8080` | 监听端口 |
| `DATA_DIR` | `./data`（桌面版默认 `os.UserConfigDir()/QidianPanSearch`） | 数据根目录（SQLite、初始密码、桌面日志与缓存） |
| `DB_PATH` | `<DATA_DIR>/qidian.db` | SQLite 文件路径 |
| `CACHE_DIR` | `<DATA_DIR>/cache` | 兼容保留目录 |
| `API_KEY` | 空 | 固定/覆盖一个默认 API Key（留空自动生成） |
| `PROXY_URL` | 空 | 全局出口代理；回退顺序 `PROXY_URL → SOCKS5_PROXY → HTTP_PROXY` |
| `SEARCH_TIMEOUT_MS` | `20000` | 单次聚合搜索超时（毫秒） |
| `STREAM_VERIFY_TIMEOUT_MS` | `45000` | 流式检测的额外时间预算（毫秒） |
| `CORS_ORIGINS` | `*` | 允许的跨域来源 |
| `TRUST_PROXY` | `false` | 位于可信反向代理之后时设为 `true`，用于识别真实客户端 IP（X-Forwarded-For）与 HTTPS（X-Forwarded-Proto） |
| `LOG_LEVEL` | `info` | 日志级别 |
| `QIDIAN_EDITION` | 空（Linux 构建/安装为 `linux`，Docker 镜像为 `docker`） | 更新通道与安装包选择；桌面端由程序自动传入 `windows` / `macos` |
| `QIDIAN_STAGED_UPDATE` | 空 | 设为 `1` 时允许 Linux/Docker 从 `<DATA_DIR>/bin/qidianpansou` 启动升级暂存的新版本 |

Docker 构建参数（`deploy/Dockerfile`）：`REGISTRY`（基础镜像前缀）、`APK_MIRROR`（Alpine 源）、`GOPROXY`。

---

## 6. 数据库

SQLite 由 `internal/store` 管理，启动时自动建表与补齐缺失列（只做追加式迁移，不删除已有表/列）。

| 表 | 用途 |
|---|---|
| `settings` | 应用设置、管理密码哈希、会话密钥 |
| `plugins` | 在线搜索源配置（启动时补齐默认项，不覆盖用户修改） |
| `api_keys` | API Key（仅存展示用掩码） |
| `verify_cache` | 链接检测结果缓存 |
| `link_subscriptions` | 常用分享地址收藏与内容更新记录 |
| `query_cache` | 上游查询结果缓存 |
| `keyword_subscriptions`、`subscription_updates`、`static_sources` | 旧版本兼容保留，新版本不再写入 |

---

## 7. 数据源

- 所有搜索来源位于 `internal/source/`，由 `aggregator` 统一并发调用。
- 新增一个公开 JSON 源：
  1. 在 `internal/source/pansou/` 对应文件实现插件接口（`ID()` + `Search()`），通过 `doJSONRequest` 发起请求；
  2. 用 `convertShortLinks()` 把上游返回的链接结构转成 `model.ResourceLink`；
  3. 在 `defaultPluginRegistry()` 中注册；
  4. 在 `store.seedDefaults()` 中补充默认配置；
  5. 补单测并做端到端验证。
- 来源配置（启用状态、地址、超时等）可在控制台设置或通过 `/api/v1/sources` 查看。

---

## 8. 链接检测

检测结果状态：

| 状态 | 含义 |
|---|---|
| `valid` | 明确确认链接有效 |
| `pwd_required` | 分享存在，需要提取码 |
| `invalid` | 失效、取消或不存在 |
| `unknown` | 网络异常、验证码或上游无法判断（不视为可用） |
| `unchecked` | 尚未检测（不视为可用） |

检测模块保持匿名访问，不读取用户登录态，不绕过验证码或反爬；同一链接的并发检测会合并执行。

---

## 9. HTTP 接口一览

公开接口：`GET /api/v1/health`、`GET /openapi.json`、`/api/auth/*`

外部 API（需 API Key：`X-API-Key` / `Authorization: Bearer` / `?api_key=`）：

```
GET  /api/v1/search            q,page,page_size,platform,category,sort,only_valid,verify,format
GET  /api/v1/search/stream     SSE 流式搜索
GET  /api/v1/items/{id}
POST /api/v1/verify
GET  /api/v1/sources
GET/POST /api/v1/subscriptions/links
POST /mcp                      JSON-RPC 2.0（search_resources / get_item / verify_links / list_sources / list_subscriptions / add_link_subscription）
```

控制台接口（已启用管理密码时需先登录；免密模式下可直接访问，桌面端跨源写请求仍校验 Origin 白名单）：

```
GET/POST   /api/console/search[/stream]
POST       /api/console/verify
GET        /api/console/stats
GET/PUT    /api/console/plugins
GET/PUT    /api/console/settings
GET/POST   /api/console/ai-toggle      # 读取 / 切换 AI 调用（MCP）开关
POST/PUT   /api/console/admin-password # 设置或修改管理密码
DELETE     /api/console/admin-password # 关闭管理密码（仅非飞牛端）
GET/POST   /api/console/subscriptions/links
GET/PUT/DELETE /api/console/sources-config      # 读取/覆盖搜索源等级与启用状态；DELETE 恢复默认
POST       /api/console/sources-config/sync     # 强制重新检测云端 sources.json / mirrors.json
GET        /api/console/update                  # 更新状态缓存
POST       /api/console/update/check            # 立即检测 GitHub Releases（多镜像竞速）
POST       /api/console/update/apply            # 下载校验并安装更新（Windows/macOS/Linux/Docker）
```

完整的参数与响应结构见 `GET /openapi.json`。

鉴权策略补充：非飞牛平台默认不启用管理密码，首次打开可直接使用；在设置中自行启用密码后，除 `/api/console/search`、`/search/stream`、`/items/`、`/verify` 为公开只读接口外，其余 `/api/console/*` 均经 `requireConsole` 要求登录。飞牛端（`QIDIAN_EDITION=fnos` 或 `Options{Edition:"fnos"}`）强制启用保护且不可关闭；首次启动若没有密码哈希，会设置初始管理密码 `123456` 并启用保护，`GET /api/auth/status` 返回 `admin_password_enabled: true`、`authenticated: false`、`setup_required: false`，所有 `/api/console/*`（除公开搜索只读接口）返回 401；打开应用和搜索无需密码，首次进入管理功能时用初始密码登录，之后可在设置中修改（飞牛端修改密码要求至少 8 位且包含字母和数字）。升级时会清除旧版随机生成的 `initial_password.txt`/对应哈希并恢复初始密码 `123456`，已自行修改的自定义密码保留。运行中若密码哈希缺失，`GET /api/auth/status` 返回 `setup_required: true`，`POST /api/auth/setup` 仍可设置新密码并自动登录；重启后恢复初始密码 `123456`。桌面端鉴权补充：桌面模式（`appcore.Options{DesktopAuth: true}`）下 `/api/auth/status` 返回 `desktop: true`，默认 `admin_password_enabled: false`（免密）；如用户手动启用密码，`/api/auth/login` 除设置会话 Cookie 外额外返回 `desktop_token`，后续请求可用 `X-Qidian-Desktop-Session` 请求头携带该令牌。该请求头仅在桌面端启用时被接受，普通服务端部署不会识别它；桌面端 CORS 仅允许 Wails WebView 来源（`http://wails.localhost`、`https://wails.localhost`、`wails://wails`），其他网页 Origin 的跨源请求与写操作均被拒绝。

---

## 10. 前端

```
web/src/
├─ main.ts / style.css
├─ App.vue                    # 侧边栏 / 底部导航、主题、管理密码
├─ api.ts                     # 请求封装、SSE 流式搜索、提取码拼接
├─ types.ts                   # API 类型、平台与状态元数据
└─ views/
   ├─ SearchView.vue          # 搜索、筛选、逐行结果列表
   ├─ AICallView.vue          # AI 调用：MCP 开关、调用说明与提示词、客户端配置、连接测试
   ├─ SubscriptionsView.vue   # 分享地址收藏
   ├─ ApiKeysView.vue         # API Key 与接入示例
   └─ SourcesSettingsView.vue # 设置页（含搜索源与优先级、版本更新、AI 调用开关、管理密码）
```

界面约定：

- 文案面向普通用户，不展示内部实现术语、内部状态字段或数据源标识。
- 搜索首页不自动展示资源；搜索结果每条可用链接一行，标题可直接点击打开（自动带入并复制提取码）。
- 只展示已确认可用的链接，失效/未确认链接不进入列表。
- 移动端（390px）不得出现横向溢出；改动 UI 后请同时检查桌面 1440px 与移动 390px。
- 前端构建：`cd web && npm install && npm run build`（产物在 `internal/webui/dist`）。

---

## 11. 构建、测试与部署

### 本地

```bash
cd web && npm install && npm run build && cd ..
go build -o bin/qidianpansou ./cmd/server
go test ./...
```

### Docker

直接使用预构建多架构镜像（推送到 `main` 或 `v*` 标签时由 `.github/workflows/docker-image.yml` 自动构建）：

```bash
docker compose up -d        # 拉取 ghcr.io/kaixin88/qidianpansou:latest
```

本地从源码构建镜像：

```bash
docker build -f deploy/Dockerfile -t qidianpansou:local .
```

或指定版本标签启动：

```bash
IMAGE_TAG=1.3.2 docker compose up -d
```

多架构构建（本地已安装 buildx 时）：

```bash
docker buildx build --platform linux/amd64,linux/arm64 -f deploy/Dockerfile -t qidianpansou:latest .
```

### 一键安装脚本（install.sh）

`install.sh` 支持三种模式：

- `sudo bash install.sh`：Linux 原生安装（systemd），自动识别 `x86_64` / `aarch64`，从 GitHub Releases 下载 `qidianpansou-linux-<arch>` 到 `/opt/qidianpansou`，数据目录 `/var/lib/qidianpansou`，服务名 `qidianpansou`；
- `sudo bash install.sh docker`：下载根目录 `docker-compose.yml` 并用 Docker Compose 启动；
- `sudo bash install.sh uninstall`：卸载原生程序与 systemd 服务，保留数据目录。

升级支持：安装成功后写入 `${INSTALL_DIR}/run.sh`（优先执行 `${DATA_DIR}/bin/qidianpansou`，否则执行 `${INSTALL_DIR}/qidianpansou`），systemd 设置 `QIDIAN_EDITION=linux`、`QIDIAN_STAGED_UPDATE=1` 与 `Restart=always`。应用内升级时 `internal/updater` 将新二进制原子写入 `${DATA_DIR}/bin/qidianpansou` 与 `VERSION` 后退出，systemd 自动拉起即完成切换。Docker 镜像通过 `deploy/entrypoint.sh` 比较镜像内 `/app/VERSION` 与持久卷 `$DATA_DIR/bin/VERSION`，仅当暂存版本更新时使用暂存二进制，重新拉取新镜像则镜像版本优先。

支持环境变量 `PORT`、`VERSION`、`DATA_DIR`、`INSTALL_DIR`、`COMPOSE_DIR`。修改时注意保持 LF 换行，并同步更新 README 中的默认路径与端口。

### 发布资产

GitHub Releases 需要上传：

- `JuhePanSearch.fpk`：飞牛 fnOS 签名应用包（版本号在 manifest 与 release tag 中）；
- `qidianpansou-linux-amd64`、`qidianpansou-linux-arm64`：Linux 原生单文件程序；
- `qidianpansou-desktop-windows-amd64.zip`（内含 `qidianpansou.exe`）与 `qidianpansou.exe`：Windows 64 位桌面版；
- `qidianpansou-desktop-windows-386.zip`（内含 `qidianpansou-386.exe`）与 `qidianpansou-386.exe`：Windows 32 位桌面版；
- fixed 版单独发布在 tag `fixed-v<版本>` 的 prerelease Release（标题 `起点聚合网盘搜索 v<版本> fixed`，与标准版同版本号；必须勾选 prerelease，避免抢占 `/releases/latest` 影响标准版更新检测）：`qidianpansou-v<版本>-fixed-windows-64bit.exe/.zip`（64 位）、`qidianpansou-v<版本>-fixed-windows-32bit.exe/.zip`（32 位），zip 内含同名目录、exe 和 `使用说明.txt`；
- `qidianpansou-desktop-macos-universal.zip`、`qidianpansou-desktop-macos-universal.dmg`：macOS 通用版（Intel + Apple Silicon）；
- 源码压缩包由 GitHub 自动生成。

Docker 镜像通过 GitHub Actions 使用 `GITHUB_TOKEN` 推送到 `ghcr.io/kaixin88/qidianpansou`，标签包括 `latest`（main 分支）、版本 tag（如 `1.3.2` / `v1.3.2`）与 `sha-<短哈希>`。首次发布后需确认 GHCR 包可见性为 public，NAS 匿名拉取才可用。当前 1.3.2 发布的可拉取标签包括 `latest`、`1.3.2` 与 `v1.3.2`。

注意事项：

- Dockerfile 不要写 `# syntax=docker/dockerfile:1.7`。
- Alpine 源可通过 `APK_MIRROR` 参数替换（如 `mirrors.aliyun.com`）。
- `./data` 以 bind mount 挂载时，入口脚本会先修正目录属主再降权运行。
- 不要把宿主机的 `web/node_modules` 带进 Linux 构建上下文，只同步源码与 `package*.json`。
- 首次启动会在 `DATA_DIR` 生成 SQLite 数据库与默认配置。

### 桌面版（Windows / macOS）

桌面端代码位于 `desktop/`，使用 Wails v2.17.6，复用 `internal/appcore` 与 `internal/webui`。`desktop/main.go` 带 `//go:build desktop` 标签，Wails 构建时会自动传入，因此常规 `go vet ./...` / `go test ./...` 在 Linux CI 下会自动忽略桌面包。

架构要点：

- `main()` 在调用 `wails.Run` 前同步执行后端初始化：`appcore.Open(cfg, appcore.Options{DesktopAuth: true, Edition: runtime.GOOS, FixedEdition: fixedEdition})`；`-tags fixed` 构建时 `fixedEdition=true`，`appcore` 不创建更新服务，搜索源目录只应用内嵌 `catalog/sources.json` 的 10 个默认启用源且不发起任何云端检测，`/api/console/update*` 与 `/api/console/sources-config*` 返回 404，前端 `desktopInfo.edition="fixed"` 据此隐藏「搜索源与优先级」「版本更新」面板并在标题栏/侧栏显示 `fixed`；标准版保持全部在线功能；
- Wails AssetServer 仅负责提供内嵌前端：`/` 与 `/index.html` 读取 `webui.Assets()` 的 index.html 并注入 `window.__QIDIAN_DESKTOP__={apiBase,version,dataDir,edition}`，其余静态资源请求转发给 `core.Server.Handler()`；
- 前端 `web/src/api.ts` 在桌面模式下把所有 `/api/...` 请求发往注入的 `apiBase`（`credentials: 'omit'`）；若用户手动启用管理密码，登录后把 `desktop_token` 存入 `localStorage` 的 `qidian_desktop_session`，后续请求带 `X-Qidian-Desktop-Session` 头；`web/src/main.ts` 全局拦截 `http/https` 的 `<a href>`，改用系统默认浏览器打开；
- 桌面模式下不显示 IPv6 公网监听设置卡片（`SourcesSettingsView.vue`）；
- Wails 绑定了 `DesktopApp` 的三个方法：`GetVersion()`、`OpenDataDir()`、`OpenExternalURL(raw)`（仅允许 http/https）。

数据目录：

- Windows：`%APPDATA%\QidianPanSearch`（`qidian.db`、`desktop.log`；仅 1.0.x 自动设密遗留时有 `initial_password.txt`，升级后会自动清理为免密）
- macOS：`~/Library/Application Support/QidianPanSearch`
- 仍可用 `DATA_DIR` / `DB_PATH` / `CACHE_DIR` 环境变量覆盖，日志位于 `<DATA_DIR>/desktop.log`。

构建命令（先构建前端，产物输出到 `internal/webui/dist`）：

```bash
cd web && npm ci && npm run build && cd ..
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.6
cd desktop

# Windows x64 与 32 位（产物 desktop/build/bin/qidianpansou.exe，依赖系统 WebView2）
wails build -s -skipbindings -nosyncgomod -clean -platform windows/amd64
wails build -s -skipbindings -nosyncgomod -clean -platform windows/386

# fixed 版（同一套代码，额外传入 fixed 构建标签）
wails build -s -skipbindings -nosyncgomod -clean -tags fixed -platform windows/amd64
wails build -s -skipbindings -nosyncgomod -clean -tags fixed -platform windows/386

# 一键构建标准版 + fixed 版全部 Windows 64/32 安装包并输出到 dist/
pwsh -File scripts/build-windows.ps1

# macOS 通用版（Intel + Apple Silicon，需在 macOS 上构建，产物 desktop/build/bin/qidianpansou.app）
wails build -s -skipbindings -nosyncgomod -clean -platform darwin/universal
```

配置与打包细节：

- 版本号：`internal/version/version.go` 是所有版本与 fixed 版的唯一版本源，`scripts/build-windows.ps1` 会据此同步 `desktop/wails.json` 的 `info.productVersion` 与 `desktop/build/windows/info.json` 的版本资源；构建 fixed 包时脚本会临时把产品名/文件描述写成 `起点聚合网盘搜索 fixed` / `起点聚合网盘搜索 v<版本> fixed`，构建结束后恢复标准版元数据；
- 图标：`desktop/build/appicon.png`（1024×1024）是唯一图标源，Wails 构建 Windows 时生成 `desktop/build/windows/icon.ico`，构建 macOS 时生成 `Contents/Resources/iconfile.icns`；
- macOS：`desktop/build/darwin/Info.plist` 的 bundle id 为 `cn.kaixin88.qidianpansou`，已配置 `NSAppTransportSecurity` 允许访问本机回环 HTTP 服务；未签名/未公证，发布包做 ad-hoc 签名（`codesign --force --deep --sign -`）；
- Windows：`desktop/build/windows/info.json` 使用字面量 `0409` 语言版本资源；`desktop/build/bin/` 与 `desktop/*-res.syso` 已在 `.gitignore` 中忽略，不要提交构建产物；
- CI：`.github/workflows/desktop.yml` 在 push、PR 与 `v*` 标签时分别在 `windows-latest`（amd64 + 386 矩阵）与 `macos-latest` 构建，Windows 产物为 `qidianpansou-desktop-windows-amd64.zip`（内含 `qidianpansou.exe`）与 `qidianpansou-desktop-windows-386.zip`（内含 `qidianpansou-386.exe`），macOS 产物为 `qidianpansou-desktop-macos-universal.zip` / `.dmg`，并作为 Actions Artifacts 上传；macOS 任务会校验 `lipo -archs` 同时包含 `x86_64` 与 `arm64` 并验证 ad-hoc 签名。发布时必须把 Windows 32 位与 64 位资产都上传到 GitHub Release，更新器按 `runtime.GOARCH` 分别选择 `qidianpansou.exe` / `qidianpansou-386.exe`。

### 飞牛 fnOS（FPK）

`fnos/package/` 是应用包骨架，`fnos/build.ps1` 负责交叉编译与打包：

```
fnos/
├─ build.ps1                     # 校验 → go test → 交叉编译 linux/amd64+arm64 → fnpack → 产物校验
└─ package/
   ├─ manifest                   # appname=JuhePanSearch、version、display_name、service_port=8520 等
   ├─ ICON.PNG / ICON_256.PNG    # 应用中心图标
   ├─ app/ui/config              # 桌面入口（type=url, http, port=8520, allUsers）
   ├─ app/ui/images/             # 入口图标 icon_64.png / icon_256.png
   ├─ config/privilege           # 运行用户 juhepansou（run-as: package，飞牛包沿用旧名）
   ├─ config/resource            # {}
   ├─ cmd/                       # main / install_* / upgrade_* / uninstall_* / config_*
   └─ wizard/                     # 空（无安装向导）
```

- 构建：`pwsh -File fnos/build.ps1`，签名材料目录用 `FNOS_SIGN_DIR` 或 `-SignDir` 指定（内含 `fnpack.exe`、`developer.key`、`developer.crt`），产物输出到 `dist/JuhePanSearch.fpk`（飞牛端沿用 `JuhePanSearch` /「聚合网盘搜索」，不带「起点」）；-NoSign 仅用于本地调试。脚本交叉编译 FPK 内二进制时通过运行环境 `QIDIAN_EDITION=fnos` 标记飞牛端（禁用应用内更新、默认启用管理密码保护、初始密码 `123456` 可在设置中修改），同时输出到 `dist/qidianpansou-linux-{amd64,arm64}` 的独立 Linux 二进制。签名材料不进入仓库、暂存目录和产物（脚本会校验包内无 `*.key`、签名包含 `META-INF/*`）。
- 运行：`cmd/main` 以 `HOST=0.0.0.0 PORT=${TRIM_SERVICE_PORT:-8520}` 启动 `bin/juhe-pan-search-linux-<arch>`，数据在 `${TRIM_PKGVAR}/data`（`juhe.db`）、日志 `${TRIM_PKGVAR}/server.log`（≥5MB 滚动 `.1`）、`umask 077`。
- 升级：`upgrade_init` 停进程并把数据库备份到 `${TRIM_PKGVAR}/backup`（`sqlite3` 可用时 `.backup` 为 `juhe.db.<旧版本>.bak`，否则整目录复制到 `backup/<旧版本>/`）；数据库结构迁移由程序启动时幂等完成。
- 卸载：`uninstall_init` 仅停进程，保留 `${TRIM_PKGVAR}` 下的数据。
- 脚本必须 LF 换行、UTF-8 无 BOM（`build.ps1` 会自动规范化并校验）。
- `build/`、`dist/` 属构建产物，不提交。

---

## 12. 路线图

- Phase 1：NAS / Web 服务端（搜索、收藏、接口、检测、部署）
- Phase 2：Windows / macOS 桌面版（Wails v2，已实现）
- Phase 3：移动端（复用同一套 API）