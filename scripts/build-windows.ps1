param(
    [switch]$SkipWeb,
    [switch]$SkipTests,
    [switch]$OnlyFixed
)

$ErrorActionPreference = 'Stop'
$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root

$versionFile = Join-Path $Root 'internal\version\version.go'
$versionMatch = Select-String -Path $versionFile -Pattern 'const\s+Version\s*=\s*"([^"]+)"'
if (-not $versionMatch) { throw "无法从 $versionFile 读取版本号" }
$Version = $versionMatch.Matches[0].Groups[1].Value
$WindowsVersion = "$Version.0"

$wailsCmd = Get-Command wails -ErrorAction SilentlyContinue
if (-not $wailsCmd) {
    $goPath = (& go env GOPATH 2>$null | Select-Object -First 1)
    if ($goPath) {
        $candidate = Join-Path $goPath 'bin\wails.exe'
        if (Test-Path $candidate) { $wailsCmd = Get-Command $candidate }
    }
}
if (-not $wailsCmd) { throw '找不到 wails 命令，请先安装 Wails CLI v2.17.6' }
$Wails = $wailsCmd.Source

function Write-Utf8NoBom([string]$Path, [string]$Content) {
    [IO.File]::WriteAllText($Path, $Content, (New-Object Text.UTF8Encoding($false)))
}

function Set-StandardMetadata([string]$Dir, [string]$Ver, [string]$WinVer) {
    $wailsPath = Join-Path $Dir 'desktop\wails.json'
    $w = [IO.File]::ReadAllText($wailsPath)
    $w = [regex]::Replace($w, '"productName":\s*"[^"]*"', '"productName": "起点聚合网盘搜索"')
    $w = [regex]::Replace($w, '"productVersion":\s*"[^"]*"', '"productVersion": "' + $Ver + '"')
    $w = [regex]::Replace($w, '"comments":\s*"[^"]*"', '"comments": "起点聚合网盘搜索桌面版（Qidian PanSearch）"')
    Write-Utf8NoBom $wailsPath $w

    $infoPath = Join-Path $Dir 'desktop\build\windows\info.json'
    $i = [IO.File]::ReadAllText($infoPath)
    $i = [regex]::Replace($i, '"file_version":\s*"[^"]*"', '"file_version": "' + $WinVer + '"')
    $i = [regex]::Replace($i, '"product_version":\s*"[^"]*"', '"product_version": "' + $WinVer + '"')
    $i = [regex]::Replace($i, '"FileDescription":\s*"[^"]*"', '"FileDescription": "起点聚合网盘搜索"')
    $i = [regex]::Replace($i, '"FileVersion":\s*"[^"]*"', '"FileVersion": "' + $WinVer + '"')
    $i = [regex]::Replace($i, '"ProductName":\s*"[^"]*"', '"ProductName": "起点聚合网盘搜索"')
    $i = [regex]::Replace($i, '"ProductVersion":\s*"[^"]*"', '"ProductVersion": "' + $Ver + '"')
    $i = [regex]::Replace($i, '"Comments":\s*"[^"]*"', '"Comments": "起点聚合网盘搜索桌面版（Qidian PanSearch）"')
    Write-Utf8NoBom $infoPath $i
}

function Set-FixedMetadata([string]$Dir, [string]$Ver, [string]$WinVer) {
    $wailsPath = Join-Path $Dir 'desktop\wails.json'
    $w = [IO.File]::ReadAllText($wailsPath)
    $w = [regex]::Replace($w, '"productName":\s*"[^"]*"', '"productName": "起点聚合网盘搜索 fixed"')
    $w = [regex]::Replace($w, '"comments":\s*"[^"]*"', '"comments": "起点聚合网盘搜索 v' + $Ver + ' fixed"')
    Write-Utf8NoBom $wailsPath $w

    $infoPath = Join-Path $Dir 'desktop\build\windows\info.json'
    $i = [IO.File]::ReadAllText($infoPath)
    $i = [regex]::Replace($i, '"FileDescription":\s*"[^"]*"', '"FileDescription": "起点聚合网盘搜索 v' + $Ver + ' fixed"')
    $i = [regex]::Replace($i, '"ProductName":\s*"[^"]*"', '"ProductName": "起点聚合网盘搜索 fixed"')
    $i = [regex]::Replace($i, '"Comments":\s*"[^"]*"', '"Comments": "起点聚合网盘搜索 v' + $Ver + ' fixed"')
    Write-Utf8NoBom $infoPath $i
}

function New-DesktopZip([string]$SourceDir, [string]$DestinationZip) {
    if (Test-Path $DestinationZip) { Remove-Item $DestinationZip -Force }
    Compress-Archive -Path $SourceDir -DestinationPath $DestinationZip -CompressionLevel Optimal
}

$dist = Join-Path $Root 'dist'
$outDir = Join-Path (Join-Path $dist "v$Version") 'Windows'
$stageRoot = Join-Path $outDir '_stage'
New-Item -ItemType Directory -Force -Path $dist, $outDir | Out-Null
Set-StandardMetadata $Root $Version $WindowsVersion
$standardWails = [IO.File]::ReadAllText((Join-Path $Root 'desktop\wails.json'))
$standardInfo = [IO.File]::ReadAllText((Join-Path $Root 'desktop\build\windows\info.json'))

try {
    if (-not $SkipWeb) {
        Push-Location (Join-Path $Root 'web')
        try {
            & npm run build
            if ($LASTEXITCODE -ne 0) { throw '前端构建失败' }
        } finally { Pop-Location }
    }
    if (-not $SkipTests) {
        & go test ./...
        if ($LASTEXITCODE -ne 0) { throw 'Go 测试失败' }
    }

    $desktopDir = Join-Path $Root 'desktop'
    $builtExe = Join-Path $desktopDir 'build\bin\qidianpansou.exe'

    if (-not $OnlyFixed) {
        Write-Host "==> 构建标准版 Windows 64 位 v$Version"
        Push-Location $desktopDir
        try {
            & $Wails build -s -skipbindings -nosyncgomod -clean -platform windows/amd64
            if ($LASTEXITCODE -ne 0 -or -not (Test-Path $builtExe)) { throw '标准版 64 位构建失败' }
        } finally { Pop-Location }
        Copy-Item $builtExe (Join-Path $outDir 'qidianpansou.exe') -Force
        $stdStage = Join-Path $stageRoot 'std-64'
        New-Item -ItemType Directory -Force -Path $stdStage | Out-Null
        Copy-Item (Join-Path $outDir 'qidianpansou.exe') (Join-Path $stdStage 'qidianpansou.exe') -Force
        New-DesktopZip (Join-Path $stdStage 'qidianpansou.exe') (Join-Path $outDir 'qidianpansou-desktop-windows-amd64.zip')

        Write-Host "==> 构建标准版 Windows 32 位 v$Version"
        Push-Location $desktopDir
        try {
            & $Wails build -s -skipbindings -nosyncgomod -clean -platform windows/386
            if ($LASTEXITCODE -ne 0 -or -not (Test-Path $builtExe)) { throw '标准版 32 位构建失败' }
        } finally { Pop-Location }
        Copy-Item $builtExe (Join-Path $outDir 'qidianpansou-386.exe') -Force
        $stdStage32 = Join-Path $stageRoot 'std-32'
        New-Item -ItemType Directory -Force -Path $stdStage32 | Out-Null
        Copy-Item (Join-Path $outDir 'qidianpansou-386.exe') (Join-Path $stdStage32 'qidianpansou-386.exe') -Force
        New-DesktopZip (Join-Path $stdStage32 'qidianpansou-386.exe') (Join-Path $outDir 'qidianpansou-desktop-windows-386.zip')
    }

    foreach ($arch in @(
            @{ Name = '64bit'; WailsArch = 'amd64' },
            @{ Name = '32bit'; WailsArch = '386' }
        )) {
        Write-Host "==> 构建 fixed 版 Windows $($arch.Name) v$Version"
        Set-FixedMetadata $Root $Version $WindowsVersion
        Push-Location $desktopDir
        try {
            & $Wails build -s -skipbindings -nosyncgomod -clean -tags fixed -platform "windows/$($arch.WailsArch)"
            if ($LASTEXITCODE -ne 0 -or -not (Test-Path $builtExe)) { throw "fixed 版 $($arch.Name) 构建失败" }
        } finally { Pop-Location }

        $baseName = "qidianpansou-v$Version-fixed-windows-$($arch.Name)"
        $exeOut = Join-Path $outDir ($baseName + '.exe')
        Copy-Item $builtExe $exeOut -Force
        $pkgDir = Join-Path $stageRoot $baseName
        New-Item -ItemType Directory -Force -Path $pkgDir | Out-Null
        Copy-Item $exeOut (Join-Path $pkgDir ($baseName + '.exe')) -Force
        $readme = @"
起点聚合网盘搜索 v$Version fixed（Windows）

版本说明：
- 版本号：v$Version fixed
- 本版本不包含应用内在线更新
- 打开即可搜索，无需注册登录

使用方法：
1. 64 位 Windows 请运行 qidianpansou-v$Version-fixed-windows-64bit.exe
2. 32 位 Windows 请运行 qidianpansou-v$Version-fixed-windows-32bit.exe
3. 免安装，双击即可使用；首次运行如遇 SmartScreen 提示，点击“更多信息 → 仍要运行”
4. 数据保存在 %APPDATA%\QidianPanSearch
"@
        Write-Utf8NoBom (Join-Path $pkgDir '使用说明.txt') $readme
        New-DesktopZip $pkgDir (Join-Path $outDir ($baseName + '.zip'))
    }
} finally {
    Write-Utf8NoBom (Join-Path $Root 'desktop\wails.json') $standardWails
    Write-Utf8NoBom (Join-Path $Root 'desktop\build\windows\info.json') $standardInfo
    if (Test-Path $stageRoot) { Remove-Item $stageRoot -Recurse -Force -ErrorAction SilentlyContinue }
}

Write-Host "==> v$Version Windows 构建完成（$outDir）："
Get-ChildItem $outDir -File | Where-Object { $_.Name -match 'qidianpansou.*(\.exe|\.zip)$' } | Sort-Object Name | ForEach-Object {
    $hash = (Get-FileHash -Algorithm SHA256 -Path $_.FullName).Hash.ToLower()
    "{0}  {1}  {2}" -f $_.Name, $_.Length, $hash
}