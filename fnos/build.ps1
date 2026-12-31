param(
    [switch]$NoSign,
    [switch]$SkipTests,
    [string]$Key = '',
    [string]$Cert = '',
    [string]$Fnpack = '',
    [string]$SignDir = ''
)
# 聚合网盘搜索 · 飞牛 fnOS FPK 构建脚本
#
# 用法（在任意目录）：
#   pwsh -File .\fnos\build.ps1 -SignDir "<受控签名材料目录>"            # 正式签名构建（默认）
#   pwsh -File .\fnos\build.ps1 -NoSign                                    # 本地无签名调试包
#   也可用环境变量 FNOS_SIGN_DIR 指定签名材料目录（内含 fnpack.exe / developer.key / developer.crt）
#   -Key / -Cert / -Fnpack 可单独覆盖；签名材料绝不复制进本仓库或输出目录。
#
# 产物：<项目根>\dist\v<版本号>\飞牛\JuhePanSearch.fpk 与 <项目根>\dist\v<版本号>\Linux\ 独立 Linux 二进制

$ErrorActionPreference = 'Stop'
$Root = Split-Path -Parent $PSScriptRoot
$Stage = Join-Path $PSScriptRoot 'build\JuhePanSearch'
$Dist = Join-Path $Root 'dist'
$manifestVersionLine = Get-Content -LiteralPath (Join-Path $PSScriptRoot 'package\manifest') -Encoding UTF8 | Where-Object { $_ -match '^\s*version\s*=' } | Select-Object -First 1
if (-not $manifestVersionLine) { throw 'manifest 缺少 version 字段' }
$Version = ($manifestVersionLine -split '=', 2)[1].Trim()
$VersionDir = Join-Path $Dist ("v$Version")
$OutDir = Join-Path $VersionDir '飞牛'
$LinuxOutDir = Join-Path $VersionDir 'Linux'

function Resolve-ToolPath([string]$given, [string]$defaultDir, [string]$fileName, [string]$what) {
    if ($given) {
        if (!(Test-Path -LiteralPath $given -PathType Leaf)) { throw "找不到$what：$given" }
        return (Resolve-Path -LiteralPath $given).Path
    }
    if ($defaultDir) {
        $candidate = Join-Path $defaultDir $fileName
        if (Test-Path -LiteralPath $candidate -PathType Leaf) { return (Resolve-Path -LiteralPath $candidate).Path }
    }
    $cmd = Get-Command $fileName -ErrorAction SilentlyContinue
    if ($cmd) { return $cmd.Source }
    throw "找不到$what（$fileName）。请通过参数或 FNOS_SIGN_DIR 指定签名材料目录。"
}

# 0. 工具
$go = Get-Command 'go' -ErrorAction SilentlyContinue
if (-not $go) { throw '找不到 go 命令，请先把 Go 加入 PATH（需要 Go 1.26+）。' }
$go = $go.Source

if (!$SignDir) { $SignDir = $env:FNOS_SIGN_DIR }
if (![string]::IsNullOrWhiteSpace($SignDir)) {
    if (!(Test-Path -LiteralPath $SignDir -PathType Container)) { throw "签名材料目录不存在：$SignDir" }
    $SignDir = (Resolve-Path -LiteralPath $SignDir).Path
} else {
    $SignDir = ''
}
if (!$NoSign) {
    $Key = Resolve-ToolPath $Key $SignDir 'developer.key' '签名私钥'
    $Cert = Resolve-ToolPath $Cert $SignDir 'developer.crt' '开发者证书'
}
$Fnpack = Resolve-ToolPath $Fnpack $SignDir 'fnpack.exe' 'fnpack 工具'

# 1. 前端产物
$distIndex = Join-Path $Root 'internal\webui\dist\index.html'
if (!(Test-Path -LiteralPath $distIndex -PathType Leaf)) {
    throw "缺少前端构建产物：$($distIndex)。请先在 web 目录执行 npm install && npm run build。"
}

# 2. 测试
if (!$SkipTests) {
    Write-Host 'Running go test ./... before packing...'
    Push-Location $Root
    try {
        & $go test ./...
        if ($LASTEXITCODE -ne 0) { throw '测试未通过，已中止打包。' }
    } finally { Pop-Location }
}

# 3. 暂存目录：拷贝包骨架并统一为 UTF-8 无 BOM、LF
if (Test-Path -LiteralPath $Stage) { Remove-Item -LiteralPath $Stage -Recurse -Force }
New-Item -ItemType Directory -Force -Path $Stage, $Dist, $OutDir, $LinuxOutDir | Out-Null
Copy-Item -Path (Join-Path $PSScriptRoot 'package\*') -Destination $Stage -Recurse -Force
foreach ($rel in @('app\bin', 'app\ui\images', 'wizard')) {
    New-Item -ItemType Directory -Force -Path (Join-Path $Stage $rel) | Out-Null
}
$utf8NoBom = New-Object System.Text.UTF8Encoding($false)
$textFiles = @('manifest', 'app\ui\config', 'config\privilege', 'config\resource')
foreach ($f in (Get-ChildItem -LiteralPath (Join-Path $Stage 'cmd') -File)) { $textFiles += ('cmd\' + $f.Name) }
foreach ($rel in $textFiles) {
    $p = Join-Path $Stage $rel
    $text = [System.IO.File]::ReadAllText($p, [System.Text.Encoding]::UTF8)
    $text = $text -replace "`r`n", "`n" -replace "`r", "`n"
    [System.IO.File]::WriteAllText($p, $text, $utf8NoBom)
}

# 4. 交叉编译 linux amd64 + arm64，写入暂存目录 app\bin
#    飞牛 FPK 与独立 Linux 二进制使用相同构建参数；飞牛端通过 QIDIAN_EDITION=fnos
#    默认启用管理密码保护：初始管理密码 123456，首次进入管理功能登录后可在设置中修改，打开应用和搜索无需密码。
$fnosLdflags = '-s -w'
$linuxLdflags = '-s -w'
$saved = @{}
foreach ($k in @('GOOS', 'GOARCH', 'CGO_ENABLED')) { $saved[$k] = [Environment]::GetEnvironmentVariable($k, 'Process') }
try {
    foreach ($arch in @('amd64', 'arm64')) {
        $env:GOOS = 'linux'; $env:GOARCH = $arch; $env:CGO_ENABLED = '0'
        $out = Join-Path $Stage ("app\bin\juhe-pan-search-linux-$arch")
        Write-Host "Building fnOS linux/$arch -> $out"
        Push-Location $Root
        try {
            & $go build -trimpath -ldflags $fnosLdflags -o $out ./cmd/server
            if ($LASTEXITCODE -ne 0) { throw "go build linux/$arch 失败，exit=$LASTEXITCODE" }
        } finally { Pop-Location }
        if (!(Test-Path -LiteralPath $out -PathType Leaf)) { throw "未生成二进制：$out" }

        $releaseOut = Join-Path $LinuxOutDir ("qidianpansou-linux-$arch")
        Write-Host "Building standalone linux/$arch -> $releaseOut"
        Push-Location $Root
        try {
            & $go build -trimpath -ldflags $linuxLdflags -o $releaseOut ./cmd/server
            if ($LASTEXITCODE -ne 0) { throw "go build standalone linux/$arch 失败，exit=$LASTEXITCODE" }
        } finally { Pop-Location }
        if (!(Test-Path -LiteralPath $releaseOut -PathType Leaf)) { throw "未生成二进制：$releaseOut" }
    }
} finally {
    foreach ($k in $saved.Keys) { [Environment]::SetEnvironmentVariable($k, $saved[$k], 'Process') }
}

# 5. 打包前校验（与 build-fpk.ps1 规则一致）
foreach ($rel in @('manifest', 'config/privilege', 'config/resource', 'ICON.PNG', 'ICON_256.PNG')) {
    if (!(Test-Path -LiteralPath (Join-Path $Stage $rel) -PathType Leaf)) { throw "缺少必要文件：$rel" }
}
foreach ($rel in @('app', 'cmd', 'wizard')) {
    if (!(Test-Path -LiteralPath (Join-Path $Stage $rel) -PathType Container)) { throw "缺少必要目录：$rel" }
}
foreach ($rel in @('config/privilege', 'config/resource', 'app/ui/config')) {
    try { Get-Content -LiteralPath (Join-Path $Stage $rel) -Raw -Encoding UTF8 | ConvertFrom-Json | Out-Null }
    catch { throw "JSON 校验失败：$rel；$($_.Exception.Message)" }
}
$manifest = @{}
Get-Content -LiteralPath (Join-Path $Stage 'manifest') -Encoding UTF8 | ForEach-Object {
    if ($_ -match '^\s*([^#=]+?)\s*=(.*)$') { $manifest[$matches[1]] = $matches[2].Trim() }
}
foreach ($field in @('appname', 'version', 'display_name', 'desc', 'source', 'platform', 'maintainer', 'service_port', 'desktop_applaunchname')) {
    if ([string]::IsNullOrWhiteSpace($manifest[$field])) { throw "manifest 缺少字段：$field" }
}
if ($manifest['source'] -ne 'thirdparty') { throw 'source 必须为 thirdparty' }
if ($manifest['platform'] -notin @('x86', 'arm', 'all')) { throw 'platform 只能为 x86、arm 或 all' }
$ui = Get-Content -LiteralPath (Join-Path $Stage 'app/ui/config') -Raw -Encoding UTF8 | ConvertFrom-Json
if ($ui.PSObject.Properties['.url'].Value.PSObject.Properties.Name -notcontains $manifest['desktop_applaunchname']) {
    throw "app/ui/config 中找不到入口：$($manifest['desktop_applaunchname'])"
}
if ($ui.PSObject.Properties['.url'].Value.($manifest['desktop_applaunchname']).port -ne $manifest['service_port']) {
    throw 'app/ui/config 的 port 与 manifest.service_port 不一致'
}
foreach ($rel in @('cmd/main', 'cmd/install_init', 'cmd/install_callback', 'cmd/upgrade_init', 'cmd/upgrade_callback', 'cmd/uninstall_init', 'cmd/uninstall_callback', 'cmd/config_init', 'cmd/config_callback')) {
    $p = Join-Path $Stage $rel
    if (!(Test-Path -LiteralPath $p -PathType Leaf)) { throw "缺少生命周期脚本：$rel" }
    $raw = [System.IO.File]::ReadAllBytes($p)
    if ([System.Text.Encoding]::UTF8.GetString($raw).Contains("`r")) { throw "脚本包含 CR 换行，需为 LF：$rel" }
    if (!([System.Text.Encoding]::UTF8.GetString($raw)).StartsWith('#!/bin/bash')) { throw "脚本缺少 #!/bin/bash：$rel" }
}

# 6. fnpack 构建
Push-Location $PSScriptRoot
try {
    if ($NoSign) {
        & $Fnpack build -d $Stage --nosign
    } else {
        & $Fnpack build -d $Stage --key $Key --cert $Cert
    }
    if ($LASTEXITCODE -ne 0) { throw "fnpack build 失败，exit=$LASTEXITCODE" }
} finally { Pop-Location }

$fpk = Get-ChildItem -LiteralPath $PSScriptRoot -Filter '*.fpk' -File | Sort-Object LastWriteTime -Descending | Select-Object -First 1
if (-not $fpk) {
    $fpk = Get-ChildItem -LiteralPath (Split-Path -Parent $Stage) -Filter '*.fpk' -File | Sort-Object LastWriteTime -Descending | Select-Object -First 1
}
if (-not $fpk) { throw '没有找到 fnpack 生成的 .fpk' }
$target = Join-Path $OutDir $fpk.Name
Move-Item -LiteralPath $fpk.FullName -Destination $target -Force

# 7. 校验产物：签名包必须带 META-INF 三件，且绝不能包含私钥
$tar = Get-Command 'tar' -ErrorAction SilentlyContinue
if ($tar) {
    $entries = & $tar.Source -tzf $target 2>$null
    if ($LASTEXITCODE -ne 0) { throw "无法读取产物（tar -tzf 失败）：$target" }
    if ($entries | Where-Object { $_ -match 'developer\.key|\.key$' }) { throw '产物中出现私钥文件，已中止！' }
    if (!$NoSign) {
        foreach ($need in @('META-INF/developer.crt', 'META-INF/signature.json', 'META-INF/checksums.json')) {
            if (!($entries | Where-Object { $_.TrimStart('./') -eq $need })) { throw "签名包缺少：$need" }
        }
    }
    Write-Host ("FPK entries: {0}" -f $entries.Count)
} else {
    Write-Warning '未找到 tar，跳过包内容校验。'
}
Write-Host ("FPK built: {0} ({1:N0} bytes)" -f $target, (Get-Item -LiteralPath $target).Length)
Write-Output $target