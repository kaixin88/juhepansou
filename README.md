<div align="center">

<img src="fnos/package/ICON_256.PNG" width="104" alt="聚合网盘搜索" />

<h1>聚合网盘搜索 · juhepansou</h1>

<p><strong>装在 NAS 和电脑上的多网盘聚合搜索：一个搜索框，影视、学习课程、软件资料都能搜。</strong><br />
影视剧、动漫综艺、考研考公、付费课程、电子书、软件工具、素材模板……输入关键词就能找，<br />
只展示刚验证可用的链接，点开标题直达网盘并自动带入提取码。</p>

<p>
  <a href="https://github.com/kaixin88/juhepansou/releases"><img src="https://img.shields.io/github/v/release/kaixin88/juhepansou?style=flat-square&label=release&color=2ea44f" alt="release"></a>
  <a href="https://github.com/kaixin88/juhepansou/stargazers"><img src="https://img.shields.io/github/stars/kaixin88/juhepansou?style=flat-square&label=stars" alt="stars"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-black?style=flat-square" alt="license"></a>
  <img src="https://img.shields.io/badge/fnOS-1.2.0%2B-111111?style=flat-square" alt="fnOS">
  <img src="https://img.shields.io/badge/Docker-amd64%20%7C%20arm64-2496ED?style=flat-square&logo=docker&logoColor=white" alt="Docker">
  <img src="https://img.shields.io/badge/Linux-systemd-FCC624?style=flat-square&logo=linux&logoColor=black" alt="Linux">
  <img src="https://img.shields.io/badge/Windows-10%2F11%20x64-0078D4?style=flat-square&logo=windows11&logoColor=white" alt="Windows">
  <img src="https://img.shields.io/badge/macOS-Intel%20%7C%20Apple%20Silicon-000000?style=flat-square&logo=apple&logoColor=white" alt="macOS">
</p>

<p><sub>支持安装：Windows 桌面版 · macOS 桌面版 · 飞牛 fnOS 原生应用 · 威联通 Container Station · 绿联 Docker · 群晖 Container Manager · 任意 Linux 主机</sub></p>

<p>
  <a href="#你能用它搜什么">能搜什么</a> ·
  <a href="#windows--macos-桌面版">桌面版下载</a> ·
  <a href="#支持设备与一键安装">一键安装</a> ·
  <a href="#第一次打开">第一次打开</a> ·
  <a href="#界面预览">界面预览</a> ·
  <a href="#进阶使用api-与-mcp">API / MCP</a> ·
  <a href="#配置项">配置项</a> ·
  <a href="#常见问题">常见问题</a> ·
  <a href="#开发与构建">开发</a>
</p>

</div>

## 你能用它搜什么

它就像一个装在自己 NAS 里的「资源搜索总入口」：不用装一堆客户端，也不用在各个网站之间来回翻，输入一个关键词，就会同时查找多个公开来源，把还能用的分享链接整理到一起。

| 类型 | 可以搜什么 |
| --- | --- |
| 影视娱乐 | 电影、电视剧、动漫、综艺、纪录片、短剧…… |
| 学习提升 | 考研、考公、职业考证、外语、中小学学习资料…… |
| 付费课程 | 各类付费课程、技能教程、讲座与培训资料…… |
| 软件工具 | 常用软件、办公/设计工具、系统镜像、扩展组件与模板…… |
| 文档阅读 | 电子书、PDF、教材、杂志、行业报告…… |
| 更多类型 | 音乐、游戏、素材、素材模板、网盘合集……输入关键词都可以搜一搜 |

> 搜索结果来自互联网上的公开分享链接，实际能搜到多少取决于公开来源；本项目不存储文件，也不提供任何付费内容破解。

### 用起来省心的地方

| 体验 | 说明 |
| --- | --- |
| **一次搜多个来源** | 不用逐个站点找，一次搜索聚合多个公开来源的结果 |
| **只展示有效链接** | 每条链接都会先检测，确认可用的才会出现在结果里；失效或无法确认的不展示 |
| **点击标题直接打开** | 结果点开就是网盘官方页面，提取码自动带入并复制，保存/下载由你在浏览器里完成 |
| **支持常见网盘** | 夸克、百度、UC、移动云盘、阿里云盘、115、123、天翼、迅雷、PikPak、磁力、直链 |
| **收藏与更新提醒** | 收藏常看的分享，后台每 6 小时检查一次，有新增或删除会标「有更新」 |
| **数据放在自己手里** | 不登录网盘账号、不碰 Cookie；管理密码默认强制开启，IPv6 监听默认关闭 |
| **可接其他工具** | 自带 REST API、SSE 流式搜索、OpenAPI 文档和 MCP，方便接到自己的程序或 AI 客户端 |

## 支持设备与一键安装

| 设备 / 系统 | 推荐一键安装方式 | 需不需要自己编译 |
| --- | --- | --- |
| **Windows 10/11（x64）** | 绿色版 `juhepansou.exe`，解压双击即用 | 不需要 |
| **macOS（Intel / Apple Silicon）** | 通用版 `juhepansou.app`（zip / dmg），拖入「应用程序」 | 不需要 |
| **飞牛 fnOS 1.2.0+** | 原生应用包 `JuhePanSearch.fpk`，应用中心「手动安装」 | 不需要 |
| **威联通 QTS / QuTS hero** | Container Station 粘贴 Compose，一键创建 | 不需要，自动拉取预构建镜像 |
| **绿联 UGOS Pro** | Docker → 项目 → 粘贴 Compose，一键部署 | 不需要，自动拉取预构建镜像 |
| **群晖 DSM 7.2+** | Container Manager → 项目 → 粘贴 Compose | 不需要 |
| **极空间 / TrueNAS / Unraid / OMV** | Docker Compose 新建项目，粘贴同一份 Compose | 不需要 |
| **任意 Linux（amd64 / arm64）** | `install.sh` 一键安装为 systemd 服务 | 不需要 |

**一句话选择：** 个人电脑装 Windows / macOS 桌面版；飞牛用户优先装原生 FPK；威联通、绿联、群晖等 NAS 用户直接复制 Compose 一键部署；Linux 服务器或虚拟机用一键脚本。

### Windows / macOS 桌面版

适合直接在自己的电脑上用：原生窗口、界面美观、无需浏览器、无需 Docker，下载解压就能运行。桌面版数据保存在本机，与 NAS / 服务器版本互不影响。

| 系统 | 发布文件 | 使用方式 |
| --- | --- | --- |
| **Windows 10/11（x64）** | `juhepansou-desktop-windows-amd64.zip`（内含 `juhepansou.exe`） | 解压后双击 `juhepansou.exe`，单文件约 18 MB，免安装 |
| **macOS（Intel / Apple Silicon 通用）** | `juhepansou-desktop-macos-universal.zip` 或 `.dmg` | 打开 dmg，把「聚合网盘搜索」拖进「应用程序」 |

所有安装包都在 [Releases](https://github.com/kaixin88/juhepansou/releases) 页面下载。

**Windows 使用说明**

1. 解压压缩包，双击 `juhepansou.exe` 即可打开，不需要安装运行库、不需要管理员权限；
2. 程序依赖系统自带的 WebView2 Runtime（Windows 11 和大部分 Windows 10 已自带）。如果启动时提示缺少 WebView2，按弹窗提示安装 [Microsoft Edge WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/) 后再打开；
3. 首次运行如果出现 Windows SmartScreen 提示，点「更多信息 → 仍要运行」；
4. 首次启动会在数据目录 `%APPDATA%\JuhePanSearch` 生成初始管理密码文件 `initial_password.txt`。登录页可以直接点「复制密码文件路径」或「打开数据目录」拿到密码；
5. 登录后到「设置」里修改管理密码，初始密码文件会自动删除。

**macOS 使用说明**

1. 下载 `.dmg`，双击打开后把「聚合网盘搜索」拖到「应用程序」；或者解压 `.zip` 后把 `juhepansou.app` 拖进去；
2. 首次打开如果提示「无法验证开发者 / 已损坏」，这是因为应用没有 Apple 开发者签名与公证，请右键（或按住 Control 点击）应用图标，选择「打开 → 打开」；也可以到「系统设置 → 隐私与安全性」里点「仍要打开」；
3. 如果仍然被拦截，可以在终端执行下面命令去掉隔离标记后再打开：
   ```bash
   xattr -dr com.apple.quarantine /Applications/juhepansou.app
   ```
4. 首次启动的数据目录是 `~/Library/Application Support/JuhePanSearch`，初始密码在同目录的 `initial_password.txt`，登录页同样提供「复制密码文件路径」和「打开数据目录」按钮；
5. 应用同时包含 Intel（x86_64）与 Apple Silicon（arm64）架构，会自动以原生架构运行。

> 桌面版的后端服务只监听本机 `127.0.0.1` 的随机回环端口，不监听局域网或公网网卡；管理密码默认强制开启；桌面端不提供 IPv6 公网监听选项。若要在「API 与密钥」或 MCP 里接入桌面版本，地址填页面显示的 `http://127.0.0.1:<端口>`。

### 飞牛 fnOS 原生安装（推荐）

适用于飞牛 fnOS 1.2.0 及以上系统。

1. 在 [Releases](https://github.com/kaixin88/juhepansou/releases) 下载最新版 [`JuhePanSearch.fpk`](https://github.com/kaixin88/juhepansou/releases/latest/download/JuhePanSearch.fpk)；
2. 打开飞牛「应用中心 → 手动安装」，选择 `.fpk` 文件安装；
3. 如果弹出「安装文件校验失败 / 第三方应用」提示，选择 **继续安装** 即可；
4. 安装完成后从桌面「聚合网盘搜索」打开，或浏览器访问 `http://<NAS-IP>:8520/`；
5. 首次启动的初始管理密码在应用数据目录的 `initial_password.txt`，常见路径为：
   ```text
   /vol1/@appdata/JuhePanSearch/data/initial_password.txt
   ```
   存储池编号可能是 `vol2`、`vol3` 等，以实际存储位置为准。

也可以在 SSH 终端用飞牛应用中心 CLI 安装：

```bash
sudo appcenter-cli install-fpk /path/to/JuhePanSearch.fpk
```

> 已经装过同名应用时，飞牛 `install-fpk` 可能不会覆盖旧版本。建议在应用中心里点「更新 / 手动安装」；或者先备份数据目录，卸载旧版后再安装新版，数据会保留。

### 威联通 / 绿联 / 群晖等 NAS：Compose 一键部署

复制下面整段 YAML，在 NAS 的 Docker 管理界面新建项目并粘贴，保存启动即可。镜像已发布到 GitHub Container Registry，支持 `linux/amd64` 与 `linux/arm64`，会自动匹配你的 NAS 架构，**不需要在 NAS 上编译**。

```yaml
services:
  juhe-pan-search:
    image: ghcr.io/kaixin88/juhepansou:latest
    container_name: juhe-pan-search
    restart: unless-stopped
    ports:
      - "8520:8080"
    environment:
      TZ: Asia/Shanghai
    volumes:
      - juhe-data:/app/data

volumes:
  juhe-data:
```

- **威联通 QTS / QuTS hero**：打开 **Container Station → 应用程序 → 创建**，粘贴上面的 Compose，确认端口 `8520` 后部署；
- **绿联 UGOS Pro**：打开 **Docker → 项目 → 新建项目**，粘贴 Compose 并部署；
- **群晖 DSM**：打开 **Container Manager → 项目 → 新增**，选择「创建 docker-compose.yml」，粘贴后完成；
- **极空间 / TrueNAS / Unraid / OMV**：在对应的 Compose / 项目界面粘贴同一段 YAML 即可。

不同 NAS 系统版本的菜单名称可能略有差异，选择「新建项目 / Compose / YAML」入口即可。

部署后访问 `http://<NAS-IP>:8520/`（也可以把端口 `8520` 改成你喜欢的端口）。初始密码在容器数据目录里，执行下面命令查看：

```bash
docker exec juhe-pan-search cat /app/data/initial_password.txt
```

> 想直接映射到 NAS 的共享文件夹方便备份，把 `- juhe-data:/app/data` 换成 `- /你的共享目录/juhe-pan-search:/app/data` 即可。
>
> 公网环境不要直接把端口暴露到互联网；确有需要请放在 HTTPS 反向代理之后，并保持开启管理密码。

### Linux 原生一键安装（systemd）

适用于 Debian、Ubuntu、CentOS、Rocky、Alpine 等常见 Linux（支持 `x86_64` 与 `aarch64`）：

```bash
curl -fsSL https://raw.githubusercontent.com/kaixin88/juhepansou/main/install.sh -o /tmp/juhe-install.sh
sudo bash /tmp/juhe-install.sh
```

> 如果访问 GitHub 较慢，也可以先 `git clone https://github.com/kaixin88/juhepansou.git`，进入目录后直接执行 `sudo bash install.sh`。

脚本会自动完成：识别架构 → 从 Releases 下载对应程序 → 创建系统服务 → 启动并做健康检查 → 打印访问地址和初始密码位置。默认信息：

| 项目 | 默认值 |
| --- | --- |
| 程序目录 | `/opt/juhe-pan-search` |
| 数据目录 | `/var/lib/juhe-pan-search` |
| 访问端口 | `8080` |
| systemd 服务名 | `juhe-pan-search` |
| 初始密码文件 | `/var/lib/juhe-pan-search/initial_password.txt` |

可选操作：

```bash
# 换端口安装（例如 8520）
curl -fsSL https://raw.githubusercontent.com/kaixin88/juhepansou/main/install.sh -o /tmp/juhe-install.sh
sudo env PORT=8520 bash /tmp/juhe-install.sh

# 用 Docker Compose 一键部署（Linux 或支持 SSH 的 NAS）
sudo bash /tmp/juhe-install.sh docker

# 升级：重新执行安装脚本即可
# 卸载（保留数据目录）：
sudo bash /tmp/juhe-install.sh uninstall
```

## 第一次打开

1. 打开应用：Windows / macOS 桌面版直接双击应用图标，会打开独立的桌面窗口，左下角品牌旁会显示「桌面版」标识；NAS / Linux 版在浏览器访问你的地址，飞牛 FPK 默认是 `http://<NAS-IP>:8520/`，Docker 和 Linux 脚本默认是 `http://<NAS-IP>:8080/`。
2. 用初始管理密码登录（见上面对应安装方式的密码文件位置），**登录后先在「设置」里修改管理密码**；修改成功后初始密码文件会自动删除。桌面版初始密码文件位于 `%APPDATA%\JuhePanSearch\initial_password.txt`（Windows）或 `~/Library/Application Support/JuhePanSearch/initial_password.txt`（macOS），登录页的遮罩上可以直接点「复制密码文件路径」或「打开数据目录」。
3. 在搜索框输入想找的内容，例如「两京十五日」「考研数学」「PS 教程」，结果会逐条检测，确认可用的链接逐行显示。
4. 点击标题即可打开网盘页面（桌面版会自动调用系统默认浏览器打开），提取码会自动带入并复制，再保存到自己的网盘。
5. 看到有用的分享可以点收藏；也可以到「分享收藏」粘贴分享链接，之后有更新会提醒你。
6. 想把这套搜索能力接到别的程序或 AI 客户端，在「API 与密钥」里复制密钥和示例即可；桌面版这里的接口地址是本机回环地址 `http://127.0.0.1:<端口>`。

> 控制台**始终启用管理密码**：未登录时不能查看完整 API 密钥，也不能修改设置、收藏、订阅和管理密码。管理密码不能关闭。

## 界面预览

桌面版与 Web 端使用同一套界面，桌面窗口打开后侧栏会显示「桌面版」标识。

| 搜索首页 | 搜索结果 |
| --- | --- |
| <img src="docs/screenshots/home.png" alt="搜索首页"> | <img src="docs/screenshots/search.png" alt="搜索结果"> |
| **API 与密钥** | **分享收藏** |
| <img src="docs/screenshots/api.png" alt="API 与密钥"> | <img src="docs/screenshots/subscriptions.png" alt="分享收藏"> |
| **管理密码登录** | **系统设置** |
| <img src="docs/screenshots/login.png" alt="管理密码登录"> | <img src="docs/screenshots/settings.png" alt="系统设置"> |

## 进阶使用：API 与 MCP

登录后到「**API 与密钥**」查看或新建密钥（下面用 `ag_xxx` 代替你的真实密钥）。`/api/v1/*` 与 `/mcp` 始终要求 API Key，与管理密码无关。

- NAS / Linux 版：把示例中的 `http://<你的地址>:8080` 换成你的实际访问地址，接口规范见 `http://<你的地址>:8080/openapi.json`；
- Windows / macOS 桌面版：在「API 与密钥」页面会直接显示本机接口地址 `http://127.0.0.1:<随机端口>`，接口仅本机可访问。

### REST API

```bash
# JSON 搜索
curl -H "X-API-Key: ag_xxx" \
  "http://<你的地址>:8080/api/v1/search?q=%E5%BA%86%E4%BD%99%E5%B9%B4&platform=quark&only_valid=1"

# 纯文本结果
curl -H "X-API-Key: ag_xxx" \
  "http://<你的地址>:8080/api/v1/search?q=%E5%BA%86%E4%BD%99%E5%B9%B4&format=text"

# 流式搜索（SSE）
curl -N -H "X-API-Key: ag_xxx" -H "Accept: text/event-stream" \
  "http://<你的地址>:8080/api/v1/search/stream?q=%E5%BA%86%E4%BD%99%E5%B9%B4"
```

### MCP 接入

```json
{
  "mcpServers": {
    "juhe-pan-search": {
      "url": "http://<你的地址>:8080/mcp",
      "headers": { "X-API-Key": "ag_xxx" }
    }
  }
}
```

## 配置项

完整示例见 [.env.example](.env.example)，所有环境变量均可留空使用默认值。通过 Docker 部署时，在 Compose 的 `environment` 或 `.env` 中设置；原生部署时写入 systemd 服务或启动环境变量。

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `HOST` | `0.0.0.0` | 监听地址（仅 IPv4；IPv6 默认关闭，可在 Web 界面「设置」中开启） |
| `PORT` | `8080` | 监听端口 |
| `DATA_DIR` | `./data`（桌面版默认为系统用户配置目录下的 `JuhePanSearch`） | 数据目录（数据库、初始密码文件、日志、缓存） |
| `DB_PATH` | `<DATA_DIR>/juhe.db` | 数据库文件路径 |
| `CACHE_DIR` | `<DATA_DIR>/cache` | 缓存目录（兼容保留） |
| `API_KEY` | 空 | 可选固定一个访问密钥；留空会自动生成，登录后在页面查看 |
| `PROXY_URL` | 空 | 全局出口代理（HTTP / SOCKS5），也可使用 `HTTP_PROXY` / `SOCKS5_PROXY` |
| `SEARCH_TIMEOUT_MS` | `20000` | 单次搜索超时（毫秒） |
| `CORS_ORIGINS` | `*` | 允许的跨域来源，公网部署建议改为自己的前端域名 |
| `TRUST_PROXY` | `false` | 位于可信反向代理之后时设为 `true`，用于识别真实客户端 IP 与 HTTPS |
| `LOG_LEVEL` | `info` | 日志级别：`debug` / `info` / `warn` / `error` |
| `TZ` | `Asia/Shanghai` | 时区 |

> 网络开关说明：默认只监听 IPv4 的 `0.0.0.0`。如需 IPv6 访问，登录后到「**设置 → 网络（可选）**」手动开启「允许 IPv6 访问」，页面会给出风险提示和二次确认；开启后立即生效，无需重启。
>
> 桌面版说明：Windows / macOS 桌面版固定只监听 `127.0.0.1` 的随机端口，不支持修改为局域网或公网监听，界面中也不显示 IPv6 开关；数据目录默认在 Windows 的 `%APPDATA%\JuhePanSearch` 和 macOS 的 `~/Library/Application Support/JuhePanSearch`，仍可用 `DATA_DIR`、`DB_PATH`、`CACHE_DIR` 环境变量覆盖，运行日志在数据目录的 `desktop.log`。

## 常见问题

<details>
<summary><b>忘记管理密码怎么办？</b></summary>

管理密码不能通过页面关闭，忘记时可用 SQLite 工具打开数据目录里的 `juhe.db`，删除管理密码记录后重启，服务会重新生成初始密码文件：

```sql
DELETE FROM settings WHERE key='admin_password_hash';
```

例如 Linux 原生安装：

```bash
sudo systemctl stop juhe-pan-search
sudo sqlite3 /var/lib/juhe-pan-search/juhe.db "DELETE FROM settings WHERE key='admin_password_hash';"
sudo systemctl start juhe-pan-search
sudo cat /var/lib/juhe-pan-search/initial_password.txt
```

飞牛 FPK 的数据一般在 `/vol1/@appdata/JuhePanSearch/data/juhe.db`。Docker 部署可先停止容器，用 `docker compose run --rm --entrypoint sh juhe-pan-search -c "sqlite3 /app/data/juhe.db \"DELETE FROM settings WHERE key='admin_password_hash';\""` 执行，再启动容器并查看 `/app/data/initial_password.txt`。Windows 桌面版的数据在 `%APPDATA%\JuhePanSearch\juhe.db`，macOS 桌面版在 `~/Library/Application Support/JuhePanSearch/juhe.db`，用任意 SQLite 工具执行同样的 SQL 后重启应用即可。重启后不会恢复免密登录。
</details>

<details>
<summary><b>为什么首次启动要求登录？初始密码在哪？</b></summary>

为了避免同一局域网里的其他设备在未授权的情况下读取 API 密钥或修改配置，服务首次启动会自动生成 12 位随机初始密码，并写入数据目录的 `initial_password.txt`（权限 600）。飞牛应用在 `/vol1/@appdata/JuhePanSearch/data/`，Docker Compose 在映射的 `data` 目录或容器内 `/app/data/`，Linux 脚本在 `/var/lib/juhe-pan-search/`；Windows 桌面版在 `%APPDATA%\JuhePanSearch\`，macOS 桌面版在 `~/Library/Application Support/JuhePanSearch/`。桌面版登录页可直接点「复制密码文件路径」或「打开数据目录」。登录后请立即到「设置」修改，修改成功后该文件会自动删除。
</details>

<details>
<summary><b>Windows 桌面版提示缺少 WebView2，或者双击没反应？</b></summary>

桌面版使用系统自带的 WebView2 运行时渲染界面，Windows 11 与大多数 Windows 10 已预装。如果启动时弹窗提示缺少 WebView2，请安装 [Microsoft Edge WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/) 后再打开。首次运行如果被 SmartScreen 拦截，点「更多信息 → 仍要运行」；启动失败时详细日志在 `%APPDATA%\JuhePanSearch\desktop.log`。
</details>

<details>
<summary><b>macOS 桌面版提示「无法验证开发者」「已损坏」或打不开？</b></summary>

当前 macOS 包只做了 ad-hoc 签名，没有 Apple 开发者证书公证，系统首次会拦截。请右键（或按住 Control 点击）应用图标选择「打开 → 打开」，或到「系统设置 → 隐私与安全性」点「仍要打开」。如果仍提示已损坏，在终端执行：

```bash
xattr -dr com.apple.quarantine /Applications/juhepansou.app
```

然后再打开。应用是 Intel 与 Apple Silicon 通用版本；启动日志在 `~/Library/Application Support/JuhePanSearch/desktop.log`。
</details>

<details>
<summary><b>桌面版为什么没有 IPv6 开关？接口地址是什么？</b></summary>

桌面版的后端只监听本机回环地址 `127.0.0.1` 的随机端口，不暴露给局域网或公网，因此不需要也不提供 IPv6 公网监听选项。它的 API 地址会显示在「API 与密钥」页面（形如 `http://127.0.0.1:<端口>`），仅供本机上的其他程序或 AI 客户端调用。
</details>

<details>
<summary><b>飞牛安装时提示「安装文件校验失败」？</b></summary>

这是飞牛应用中心对非商店渠道第三方安装包的常规提示，选择「继续安装」即可；安装包同时内置了 x86_64 与 ARM64 程序文件，会自动匹配 NAS 架构。
</details>

<details>
<summary><b>端口冲突或想换端口？</b></summary>

- 飞牛 FPK：应用固定使用 `8520`，如与其他应用冲突，可在飞牛应用设置中调整服务端口或停用占用程序；
- Docker Compose：修改 `ports` 中冒号左边的数字，例如 `"18080:8080"`，访问 `http://<NAS-IP>:18080/`；
- Linux 脚本：安装时执行 `sudo env PORT=8520 bash /tmp/juhe-install.sh`。
</details>

<details>
<summary><b>怎么升级？</b></summary>

- 飞牛 FPK：下载新版 `.fpk`，在应用中心手动安装覆盖；数据目录与设置会保留；
- Docker Compose：执行 `docker compose pull && docker compose up -d`；
- Linux 原生：重新执行一键安装脚本即可，脚本会替换程序并重启服务；
- Windows 桌面版：下载新版压缩包解压覆盖 `juhepansou.exe`，数据保存在 `%APPDATA%\JuhePanSearch` 不受影响；
- macOS 桌面版：下载新版 `.dmg` 把应用拖入「应用程序」替换旧版，数据保存在 `~/Library/Application Support/JuhePanSearch` 不受影响。
</details>

<details>
<summary><b>数据在哪里？怎么备份？</b></summary>

所有数据都在数据目录的 `juhe.db`（以及 `initial_password.txt`）中，备份这个目录即可。Windows 桌面版在 `%APPDATA%\JuhePanSearch`，macOS 桌面版在 `~/Library/Application Support/JuhePanSearch`，其他安装方式见上面对应章节的默认值。项目不保存网盘账号、Cookie 或文件内容，所有保存/转存/下载都由你在网盘官方页面完成。
</details>

<details>
<summary><b>为什么镜像示例是 8520，程序默认却是 8080？</b></summary>

容器内部固定监听 `8080`，Compose 里 `"8520:8080"` 表示把 NAS 的 `8520` 端口映射到容器 `8080`；统一成 `8520` 是为了和飞牛 fnOS 原生应用保持一致，方便记。你完全可以把左边的端口改成任意空闲端口。
</details>

## 开发与构建

需要 Go 1.25+、Node.js 22+。

```bash
git clone https://github.com/kaixin88/juhepansou.git
cd juhepansou

# 1. 构建前端（产物输出到 internal/webui/dist，会被内嵌进 Go 二进制）
cd web
npm ci
npm run build
cd ..

# 2. 构建与测试后端
go build -o bin/juhe-pan-search ./cmd/server
go test ./...
./bin/juhe-pan-search
```

本地构建 Docker 镜像：

```bash
docker build -f deploy/Dockerfile -t juhe-pan-search:local .
```

### 构建桌面版

桌面版基于 Wails v2，复用 `internal/appcore` 与内嵌的 `internal/webui` 前端。需要 Go 1.25+、Node.js 22+、Wails CLI v2.17.6，以及对应平台的 WebView 依赖（Windows 为 WebView2，macOS 使用系统 WebKit）。

```bash
# 先构建前端（输出到 internal/webui/dist）
cd web
npm ci
npm run build
cd ..

# 安装与 CI 一致的 Wails CLI
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.6

# Windows（x64）
cd desktop
wails build -s -skipbindings -nosyncgomod -clean -platform windows/amd64

# macOS（Intel + Apple Silicon 通用，需在 macOS 上构建）
wails build -s -skipbindings -nosyncgomod -clean -platform darwin/universal
```

产物位于 `desktop/build/bin/juhepansou.exe`（Windows）与 `desktop/build/bin/juhepansou.app`（macOS）。桌面版版本号定义在 `desktop/wails.json` 的 `info.productVersion` 与 `desktop/main.go` 的默认 `appVersion`，发版时需与其他渠道保持同一版本。GitHub Actions 工作流 [`.github/workflows/desktop.yml`](.github/workflows/desktop.yml) 会在 push、PR 和 `v*` 标签时自动构建 Windows zip、macOS zip 与 dmg（macOS 采用 ad-hoc 签名）。

更详细的目录结构、接口约定、桌面端数据目录与飞牛 FPK 打包说明见 [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md)；AI 助手接手说明见 [AGENTS.md](AGENTS.md)。

## 免责声明与许可

- 本项目只聚合互联网上的**公开分享信息与公开搜索接口**，不提供任何需要登录的网盘接口，不保存任何网盘账号或 Cookie，也不存储、上传或分发任何文件。
- 所有保存、转存、下载均由你在网盘官方页面自行完成；链接有效性检测只做公开页面的基础探测，遇到验证码、风控或反爬不会绕过。
- 搜索结果来自第三方公开信息，本项目不对内容的完整性、准确性或合法性作保证；请遵守当地法律法规与各平台服务条款，仅用于个人学习与资源检索。
- 本项目以 [MIT License](LICENSE) 开源。