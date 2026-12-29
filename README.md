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
  <img src="https://img.shields.io/badge/Windows-10%2F11%20x64%20%7C%20x86-0078D4?style=flat-square&logo=windows11&logoColor=white" alt="Windows">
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
| **一次搜多个来源** | 默认启用 10 个搜索源，一次搜索聚合多个公开来源的结果（仅网盘分享链接） |
| **搜索源可配置** | 搜索源地址与优先级保存在仓库 `catalog/sources.json`，云端每日检测更新；默认 99盘 一级、其余二级，可在「设置」随时开关或调整等级，搜索结果页也能按单个搜索源筛选 |
| **只展示有效链接** | 每条链接都会先检测，确认可用的才会出现在结果里；失效或无法确认的不展示 |
| **点击标题直接打开** | 结果点开就是网盘官方页面，提取码自动带入并复制，保存/下载由你在浏览器里完成 |
| **支持常见网盘** | 夸克、百度、UC、移动云盘、阿里云盘、115、123、天翼、迅雷、PikPak、直链（仅支持网盘分享链接，不搜索磁力） |
| **收藏与更新提醒** | 收藏常看的分享，后台每 6 小时检查一次，有新增或删除会标「有更新」 |
| **数据放在自己手里** | 不登录网盘账号、不碰 Cookie；飞牛 FPK 版默认强制管理密码，Windows / macOS / Linux / Docker 默认免密并可自行启用或关闭；IPv6 监听默认关闭 |
| **可接其他工具** | 自带 REST API、SSE 流式搜索、OpenAPI 文档和 MCP，方便接到自己的程序或 AI 客户端；AI 调用默认关闭，可在「AI 调用」页面一键开启 |

## 支持设备与一键安装

| 设备 / 系统 | 推荐一键安装方式 | 需不需要自己编译 |
| --- | --- | --- |
| **Windows 10/11（64 位 / 32 位）** | 绿色版，解压双击即用：64 位 `juhepansou.exe`，32 位 `juhepansou-386.exe` | 不需要 |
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
| **Windows 10/11（64 位）** | `juhepansou-desktop-windows-amd64.zip`（内含 `juhepansou.exe`） | 解压后双击 `juhepansou.exe`，单文件约 18 MB，免安装 |
| **Windows 10/11（32 位）** | `juhepansou-desktop-windows-386.zip`（内含 `juhepansou-386.exe`） | 解压后双击 `juhepansou-386.exe`，适用于 32 位 Windows 或老旧设备，免安装 |
| **macOS（Intel / Apple Silicon 通用）** | `juhepansou-desktop-macos-universal.zip` 或 `.dmg` | 打开 dmg，把「聚合网盘搜索」拖进「应用程序」 |

所有安装包都在 [Releases](https://github.com/kaixin88/juhepansou/releases) 页面下载。

> **fixed 版本**：如果希望使用不带在线更新、不拉取云端搜索源的特殊版本，可在 Releases 下载 **fixed** 版（如 [v1.2.0 fixed](https://github.com/kaixin88/juhepansou/releases/tag/fixed-v1.2.0)）。fixed 版与标准版版本号同步（`v1.2.0` / `v1.2.0 fixed`），Windows 同样提供 64 位与 32 位，程序窗口标题显示 `聚合网盘搜索 v1.2.0 fixed`，不检测更新、不联网拉取搜索源，搜索源固定为内置的 10 个公开源。

**Windows 使用说明**

1. 先确认系统位数：64 位 Windows 用 `juhepansou.exe`，32 位 Windows 用 `juhepansou-386.exe`；解压后双击即可打开，不需要安装运行库、不需要管理员权限；
2. 程序依赖系统自带的 WebView2 Runtime（Windows 11 和大部分 Windows 10 已自带）。如果启动时提示缺少 WebView2，按弹窗提示安装 [Microsoft Edge WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/) 后再打开；
3. 首次运行如果出现 Windows SmartScreen 提示，点「更多信息 → 仍要运行」；
4. 桌面版默认**无需管理密码**，启动后直接进入界面；数据保存在 `%APPDATA%\JuhePanSearch`。如担心他人使用你的电脑，可在「设置 → 管理密码」手动设置密码，也可随时关闭；
5. 如已设置密码并忘记，可打开数据目录，用 SQLite 工具删除 `juhe.db` 中 `settings` 表的 `admin_password_hash` 记录后重启，即恢复免密；
6. **自动更新**：应用每天首次打开会自动检测 GitHub Releases（多个国内镜像节点竞速），发现新版本后在「设置 → 版本更新」点「立即升级」，下载并校验完成后会退出并自动替换重启，无需手动重装。

**macOS 使用说明**

1. 下载 `.dmg`，双击打开后把「聚合网盘搜索」拖到「应用程序」；或者解压 `.zip` 后把 `juhepansou.app` 拖进去；
2. 首次打开如果提示「无法验证开发者 / 已损坏」，这是因为应用没有 Apple 开发者签名与公证，请右键（或按住 Control 点击）应用图标，选择「打开 → 打开」；也可以到「系统设置 → 隐私与安全性」里点「仍要打开」；
3. 如果仍然被拦截，可以在终端执行下面命令去掉隔离标记后再打开：
   ```bash
   xattr -dr com.apple.quarantine /Applications/juhepansou.app
   ```
4. 数据目录是 `~/Library/Application Support/JuhePanSearch`，桌面版默认**无需管理密码**，启动即用；可在「设置」中按需启用或关闭管理密码；
5. 应用同时包含 Intel（x86_64）与 Apple Silicon（arm64）架构，会自动以原生架构运行；
6. **自动更新**：每天首次打开自动检测 GitHub Releases（多镜像节点测速），在「设置 → 版本更新」点「立即升级」后自动下载校验、替换 `.app` 并重新打开。

> 桌面版的后端服务只监听本机 `127.0.0.1`，默认优先使用固定端口 `8520`（被占用时自动回退到随机空闲端口，以「AI 调用 / API 与密钥」页面显示的地址为准），不监听局域网或公网网卡，也不提供 IPv6 公网监听选项；管理密码默认不启用，可在「设置」中自行开启或关闭。桌面版内置 MCP 服务，开启「AI 调用」后，AI 客户端可直接连接 `http://127.0.0.1:8520/mcp`（如回退随机端口，按页面实际地址填写）。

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

部署后访问 `http://<NAS-IP>:8520/`（也可以把端口 `8520` 改成你喜欢的端口）。Docker 版默认**无需管理密码**，打开即可使用；如需防止局域网内他人查看 API 密钥或修改设置，可在「设置 → 管理密码」中开启，也可以随时关闭。

> 想直接映射到 NAS 的共享文件夹方便备份，把 `- juhe-data:/app/data` 换成 `- /你的共享目录/juhe-pan-search:/app/data` 即可。
>
> 公网环境不要直接把端口暴露到互联网；确有需要请放在 HTTPS 反向代理之后，并保持开启管理密码。
>
> 升级：v1.2.0 起镜像内置自动升级支持，可在「设置 → 版本更新」一键升级（新版本程序会暂存到持久化数据卷 `/app/data/bin`，容器重启后自动改用新版本，无需手动拉镜像）。请保持 Compose 中的 `restart: unless-stopped`；从 v1.1.0 或更早版本升级时，需先在 NAS 上执行一次 `docker compose pull && docker compose up -d`（或删除旧容器后重新拉取部署），之后即可应用内一键升级。

### Linux 原生一键安装（systemd）

适用于 Debian、Ubuntu、CentOS、Rocky、Alpine 等常见 Linux（支持 `x86_64` 与 `aarch64`）：

```bash
curl -fsSL https://raw.githubusercontent.com/kaixin88/juhepansou/main/install.sh -o /tmp/juhe-install.sh
sudo bash /tmp/juhe-install.sh
```

> 如果访问 GitHub 较慢，也可以先 `git clone https://github.com/kaixin88/juhepansou.git`，进入目录后直接执行 `sudo bash install.sh`。

脚本会自动完成：识别架构 → 从 Releases 下载对应程序 → 创建系统服务 → 启动并做健康检查 → 打印访问地址（默认免密）。默认信息：

| 项目 | 默认值 |
| --- | --- |
| 程序目录 | `/opt/juhe-pan-search` |
| 数据目录 | `/var/lib/juhe-pan-search` |
| 访问端口 | `8080` |
| systemd 服务名 | `juhe-pan-search` |
| 管理密码 | 默认免密，可在页面「设置」中启用或关闭 |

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

> 升级：v1.2.0 起脚本会生成 `run.sh` 启动包装并设置 `JUHE_STAGED_UPDATE=1`，systemd 服务可在「设置 → 版本更新」一键升级并自动重启；从旧版脚本安装的环境需重新执行一次 `sudo bash install.sh` 更新启动脚本，之后即可应用内一键升级。

## 第一次打开

1. 打开应用：Windows / macOS 桌面版直接双击应用图标，会打开独立的桌面窗口，左下角品牌旁会显示「桌面版」标识；NAS / Linux 版在浏览器访问你的地址，飞牛 FPK 默认是 `http://<NAS-IP>:8520/`，Docker 和 Linux 脚本默认是 `http://<NAS-IP>:8080/`。
2. 关于管理密码：**只有飞牛 FPK 版默认启用并强制登录**，首次打开请用初始管理密码登录（见上面对应安装方式的密码文件位置），登录后建议在「设置」里修改；Windows / macOS 桌面版、Docker 与 Linux 原生版默认**无需密码直接进入**，需要时可在「设置 → 管理密码」里自行启用或关闭。飞牛端初始密码文件位于数据目录的 `initial_password.txt`，修改密码后会自动删除。
3. 在搜索框输入想找的内容，例如「两京十五日」「考研数学」「PS 教程」，结果会逐条检测，确认可用的链接逐行显示。
4. 点击标题即可打开网盘页面（桌面版会自动调用系统默认浏览器打开），提取码会自动带入并复制，再保存到自己的网盘。
5. 看到有用的分享可以点收藏；也可以到「分享收藏」粘贴分享链接，之后有更新会提醒你。
6. 想把这套搜索能力接到别的程序或 AI 客户端：REST 接口密钥在「API 与密钥」里查看复制；AI 助手接入请打开左侧「**AI 调用**」页，开启开关后可直接复制客户端 MCP 配置和现成的 AI 提示词。桌面版的接口地址默认是 `http://127.0.0.1:8520`（如端口被占用会自动回退，以页面显示为准）。

> 管理密码说明：飞牛 FPK 版**默认启用且不可关闭**，防止局域网内未授权访问；其他端（Windows / macOS / Docker / Linux 原生）默认免密，可在「设置 → 管理密码」中设置密码或随时关闭，关闭后立即恢复免密访问。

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

到「**API 与密钥**」查看或新建密钥（下面用 `ag_xxx` 代替你的真实密钥）。`/api/v1/*` 与 `/mcp` 始终要求 API Key，与管理密码无关。

- NAS / Linux 版：把示例中的 `http://<你的地址>:8080` 换成你的实际访问地址，接口规范见 `http://<你的地址>:8080/openapi.json`；
- Windows / macOS 桌面版：默认本机接口地址为 `http://127.0.0.1:8520`（端口被占用时自动回退随机端口，以「API 与密钥 / AI 调用」页面显示的地址为准），仅本机可访问。

### 让 AI 助手调用（MCP，推荐）

左侧菜单点「**AI 调用**」即可一站式完成：

1. 打开「AI 调用」开关（**默认关闭**，仅控制 `/mcp`，不影响 REST API）；
2. 选择要使用的 API 密钥，复制对应客户端的 MCP 配置（通用 Streamable HTTP、Claude Code、Claude Desktop 等）；
3. 复制页面上的「**AI 调用说明与提示词**」发给 AI 助手 —— 提示词里已经填好 MCP 地址、完整密钥和 6 个工具的用法，并明确要求 AI 搜索后用 `verify_links` / `get_item` 复核链接有效性，再按匹配度、平台、更新时间等维度筛选优选，只输出有效结果和推荐理由；
4. 可点「测试 MCP 连接」验证当前地址和密钥是否正常（会显示可用工具数量）。

```json
{
  "mcpServers": {
    "juhe-pan-search": {
      "type": "streamableHttp",
      "url": "http://<你的地址>:8520/mcp",
      "headers": { "X-API-Key": "ag_xxx" }
    }
  }
}
```

> 仅支持 stdio 的客户端（如旧版 Claude Desktop）可使用 `npx -y mcp-remote http://<你的地址>:8520/mcp --header "X-API-Key: ag_xxx"`，页面会自动生成对应 JSON。MCP 未开启时调用 `/mcp` 会返回 HTTP 403 `ai_disabled`。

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

## 配置项

完整示例见 [.env.example](.env.example)，所有环境变量均可留空使用默认值。通过 Docker 部署时，在 Compose 的 `environment` 或 `.env` 中设置；原生部署时写入 systemd 服务或启动环境变量。

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `HOST` | `0.0.0.0` | 监听地址（仅 IPv4；IPv6 默认关闭，可在 Web 界面「设置」中开启） |
| `PORT` | `8080` | 监听端口 |
| `DATA_DIR` | `./data`（桌面版默认为系统用户配置目录下的 `JuhePanSearch`） | 数据目录（数据库、飞牛端初始密码文件、日志、缓存） |
| `DB_PATH` | `<DATA_DIR>/juhe.db` | 数据库文件路径 |
| `CACHE_DIR` | `<DATA_DIR>/cache` | 缓存目录（兼容保留） |
| `API_KEY` | 空 | 可选固定一个访问密钥；留空会自动生成，登录后在页面查看 |
| `PROXY_URL` | 空 | 全局出口代理（HTTP / SOCKS5）；服务端也可使用 `HTTP_PROXY` / `SOCKS5_PROXY`，桌面版仅使用应用内设置或 `PROXY_URL` / `SOCKS5_PROXY`（不继承系统 `HTTP_PROXY`） |
| `SEARCH_TIMEOUT_MS` | `20000` | 单次搜索超时（毫秒） |
| `CORS_ORIGINS` | `*` | 允许的跨域来源，公网部署建议改为自己的前端域名 |
| `TRUST_PROXY` | `false` | 位于可信反向代理之后时设为 `true`，用于识别真实客户端 IP 与 HTTPS |
| `LOG_LEVEL` | `info` | 日志级别：`debug` / `info` / `warn` / `error` |
| `TZ` | `Asia/Shanghai` | 时区 |

> 网络开关说明：默认只监听 IPv4 的 `0.0.0.0`。如需 IPv6 访问，登录后到「**设置 → 网络（可选）**」手动开启「允许 IPv6 访问」，页面会给出风险提示和二次确认；开启后立即生效，无需重启。
>
> 桌面版说明：Windows / macOS 桌面版只监听 `127.0.0.1`，默认优先使用固定端口 `8520`，被占用时回退到随机空闲端口；不支持修改为局域网或公网监听，界面中也不显示 IPv6 开关。桌面版默认无需管理密码。数据目录默认在 Windows 的 `%APPDATA%\JuhePanSearch` 和 macOS 的 `~/Library/Application Support/JuhePanSearch`，仍可用 `DATA_DIR`、`DB_PATH`、`CACHE_DIR` 环境变量覆盖，运行日志在数据目录的 `desktop.log`。桌面版不会隐式继承系统的 `HTTP_PROXY` / `HTTPS_PROXY`，代理请在应用「设置」中填写；链接检测与 99盘 搜索优先直连，失败时自动回退到已配置的代理。

## 搜索源配置与版本更新

### 云端可配置搜索源

搜索源目录放在开源仓库的 [`catalog/`](catalog/) 目录，客户端和 NAS 端启动后会自动读取：

- [`catalog/sources.json`](catalog/sources.json)：每个搜索源的 `id`、`name`、`kind`、`base_url`、`level`（1–5，数字越小优先级越高）、`enabled`、`priority` 与说明；
- [`catalog/mirrors.json`](catalog/mirrors.json)：GitHub Releases API 与 raw 文件的直连地址、多个国内加速镜像前缀（如 `gh-proxy.com`、`gh-proxy.org`）与超时配置。

默认策略：**99盘（99pan.cn）为一级搜索源，其余全部为二级**，默认启用 10 个源；一级搜索结果始终排在二级之前，同等级时 99盘 优先。你可以在「**设置 → 搜索源与优先级**」中：

- 勾选/取消任意搜索源的启用状态；
- 用下拉框把每个搜索源调整为一级至五级，立即生效；
- 点「立即检测云端配置」强制刷新，或点「恢复默认」清除自己的手动覆盖；
- 在搜索结果页顶部按「全部搜索源 / 单个搜索源」筛选查看。

配置拉取规则：应用**首次打开**以及之后**每天首次打开**时自动检测一次（同一次启动和同一天内不重复请求）；拉取时同时向直连和多个镜像节点发起请求，采用最先返回且通过校验的结果。**如果联网失败、超时或云端 JSON 缺失/格式无效，会自动回退到安装包内置的默认配置**，不影响搜索。升级安装包后内置默认配置也会同步更新。

### 各端更新方式

除飞牛 FPK（由飞牛应用中心统一更新，应用内不提供升级）外，各端每天首次打开自动检测 GitHub Releases，也可在「**设置 → 版本更新**」手动检查并升级。检测和下载都会在直连与多个 GitHub 镜像节点之间测速，优先选择最快可用节点，并校验文件大小与 SHA256。**fixed 版不包含任何在线更新与云端搜索源检测**，需要升级时手动下载新版 fixed 包即可。

| 端 | 检测更新 | 一键升级 | 说明 |
| --- | --- | --- | --- |
| Windows 桌面版 | 支持 | 支持 | 自动下载新 exe，退出后由脚本替换并重新启动 |
| Windows 桌面版 fixed | 不支持 | 不支持 | 无在线更新、无云端搜索源，升级时手动下载新版 fixed 包 |
| macOS 桌面版 | 支持 | 支持 | 自动下载通用 zip，解压替换 `.app` 并重新打开 |
| Linux 原生（install.sh） | 支持 | 支持 | 新版本写入数据目录 `bin/`，systemd 重启后自动使用新程序 |
| Docker / NAS（威联通、绿联、群晖等） | 支持 | 支持（v1.2.0+ 镜像） | 新程序暂存在持久卷 `/app/data/bin`，容器重启后优先使用；旧镜像先 `docker compose pull && docker compose up -d` 一次即可 |
| 飞牛 fnOS FPK | 由应用中心更新 | 不支持 | 请在飞牛应用中心检查更新或手动安装新版 FPK |

## 常见问题

<details>
<summary><b>忘记管理密码怎么办？</b></summary>

Windows / macOS / Docker / Linux 原生版默认免密，如果你启用了密码又忘记：可用 SQLite 工具打开数据目录里的 `juhe.db`，删除管理密码记录后重启；删除后非飞牛端会恢复免密，飞牛端会重新生成初始密码文件：

```sql
DELETE FROM settings WHERE key='admin_password_hash';
```

例如 Linux 原生安装：

```bash
sudo systemctl stop juhe-pan-search
sudo sqlite3 /var/lib/juhe-pan-search/juhe.db "DELETE FROM settings WHERE key='admin_password_hash';"
sudo systemctl start juhe-pan-search
```

飞牛 FPK 的数据一般在 `/vol1/@appdata/JuhePanSearch/data/juhe.db`，删除后重启并查看同目录的 `initial_password.txt`。Docker 部署可先停止容器，用 `docker compose run --rm --entrypoint sh juhe-pan-search -c "sqlite3 /app/data/juhe.db \"DELETE FROM settings WHERE key='admin_password_hash';\""` 执行，再启动容器（恢复免密）。Windows 桌面版的数据在 `%APPDATA%\JuhePanSearch\juhe.db`，macOS 桌面版在 `~/Library/Application Support/JuhePanSearch/juhe.db`，用任意 SQLite 工具执行同样的 SQL 后重启应用即可。
</details>

<details>
<summary><b>为什么只有飞牛版要求登录？初始密码在哪？</b></summary>

为了通过飞牛应用中心审核并保护 NAS 上的服务，飞牛 FPK 版首次启动会自动生成 12 位随机初始密码，并写入应用数据目录的 `initial_password.txt`（权限 600，常见路径 `/vol1/@appdata/JuhePanSearch/data/`），默认启用且不可关闭。Windows / macOS / 桌面版、Docker 与 Linux 原生版默认**无需密码**，需要时可在「设置 → 管理密码」中自行设置或关闭；启用后密码以哈希形式保存在本机 `juhe.db` 中。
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

桌面版的后端只监听本机回环地址 `127.0.0.1`（默认固定 `8520`，被占用时回退随机端口），不暴露给局域网或公网，因此不需要也不提供 IPv6 公网监听选项。它的 API 与 MCP 地址会显示在「AI 调用」和「API 与密钥」页面（通常为 `http://127.0.0.1:8520`），仅供本机上的其他程序或 AI 客户端调用。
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

- 飞牛 FPK：下载新版 `.fpk`，在应用中心手动安装覆盖；数据目录与设置会保留（飞牛端不支持应用内升级）；
- Windows / macOS 桌面版：在「设置 → 版本更新」点「立即升级」即可自动下载、校验并重启；也可以到 Releases 手动下载覆盖安装；
- Docker Compose：v1.2.0+ 镜像可在「设置 → 版本更新」一键升级并自动重启（保持 `restart: unless-stopped`）；旧版容器先执行一次 `docker compose pull && docker compose up -d`；也可随时手动拉取新镜像；
- Linux 原生：v1.2.0+ 安装脚本支持在应用内一键升级自动重启；旧版安装先重新执行一次一键安装脚本，之后即可应用内升级；
- 云配置文件：更新失败或网络不可用时自动回退内置默认源配置，不影响正常搜索。
</details>

<details>
<summary><b>数据在哪里？怎么备份？</b></summary>

所有数据都在数据目录的 `juhe.db` 中（飞牛 FPK 版另含初始密码文件 `initial_password.txt`），备份这个目录即可。Windows 桌面版在 `%APPDATA%\JuhePanSearch`，macOS 桌面版在 `~/Library/Application Support/JuhePanSearch`，其他安装方式见上面对应章节的默认值。项目不保存网盘账号、Cookie 或文件内容，所有保存/转存/下载都由你在网盘官方页面完成。
</details>

<details>
<summary><b>为什么镜像示例是 8520，程序默认却是 8080？</b></summary>

容器内部固定监听 `8080`，Compose 里 `"8520:8080"` 表示把 NAS 的 `8520` 端口映射到容器 `8080`；统一成 `8520` 是为了和飞牛 fnOS 原生应用保持一致，方便记。你完全可以把左边的端口改成任意空闲端口。
</details>

## 开发与构建

需要 Go 1.26+、Node.js 22+。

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

桌面版基于 Wails v2，复用 `internal/appcore` 与内嵌的 `internal/webui` 前端。需要 Go 1.26+、Node.js 22+、Wails CLI v2.17.6，以及对应平台的 WebView 依赖（Windows 为 WebView2，macOS 使用系统 WebKit）。

```bash
# 先构建前端（输出到 internal/webui/dist）
cd web
npm ci
npm run build
cd ..

# 安装与 CI 一致的 Wails CLI
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.6

# Windows（64 位与 32 位）
cd desktop
wails build -s -skipbindings -nosyncgomod -clean -platform windows/amd64
wails build -s -skipbindings -nosyncgomod -clean -platform windows/386

# macOS（Intel + Apple Silicon 通用，需在 macOS 上构建）
wails build -s -skipbindings -nosyncgomod -clean -platform darwin/universal
```

产物位于 `desktop/build/bin/juhepansou.exe`（Windows）与 `desktop/build/bin/juhepansou.app`（macOS）。Windows 64 位发布文件命名 `juhepansou.exe`，32 位命名 `juhepansou-386.exe`，应用内更新会按当前系统位数自动选择安装包。桌面版版本号定义在 `desktop/wails.json` 的 `info.productVersion` 与 `desktop/main.go` 的默认 `appVersion`，发版时需与其他渠道保持同一版本。GitHub Actions 工作流 [`.github/workflows/desktop.yml`](.github/workflows/desktop.yml) 会在 push、PR 和 `v*` 标签时自动构建 Windows（64 位与 32 位）zip、macOS zip 与 dmg（macOS 采用 ad-hoc 签名）。

更详细的目录结构、接口约定、桌面端数据目录与飞牛 FPK 打包说明见 [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md)；AI 助手接手说明见 [AGENTS.md](AGENTS.md)。

## 免责声明与许可

- 本项目只聚合互联网上的**公开分享信息与公开搜索接口**，不提供任何需要登录的网盘接口，不保存任何网盘账号或 Cookie，也不存储、上传或分发任何文件。
- 所有保存、转存、下载均由你在网盘官方页面自行完成；链接有效性检测只做公开页面的基础探测，遇到验证码、风控或反爬不会绕过。
- 搜索结果来自第三方公开信息，本项目不对内容的完整性、准确性或合法性作保证；请遵守当地法律法规与各平台服务条款，仅用于个人学习与资源检索。
- 本项目以 [MIT License](LICENSE) 开源。