#!/usr/bin/env bash
# 起点聚合网盘搜索 · UGOS Pro (UGREEN NAS) UPK 构建脚本
#
# 需在 Linux (Debian 12 或兼容发行版) 上运行，以保证 UPK 内文件权限正确。
# 依赖：Go 1.26+、ugcli 1.1.0.25（https://developer.ugnas.com/en/doc/tools/ugcli.html）
#
# 用法：
#   bash ugos/pack.sh                 # 校验 + 构建 amd64/arm64 UPK（build=1）
#   BUILD=2 bash ugos/pack.sh         # 指定构建号
# 产物：ugos/build/out/build_dir/pkgs/upk/{amd64,arm64}_nasync_com.qidian.pansou_1.3.2.0001.upk
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
UGOS_DIR="$ROOT/ugos"
WORK="$UGOS_DIR/build/project"
OUT="$UGOS_DIR/build/out"
BUILD="${BUILD:-1}"
UGCLI="${UGCLI:-ugcli}"

command -v go >/dev/null 2>&1 || { echo "missing go" >&2; exit 1; }
command -v "$UGCLI" >/dev/null 2>&1 || { echo "missing ugcli (set UGCLI=/path/to/ugcli)" >&2; exit 1; }
[ -f "$ROOT/internal/webui/dist/index.html" ] || { echo "missing internal/webui/dist; build web UI first" >&2; exit 1; }

rm -rf "$WORK" "$OUT"
mkdir -p "$WORK" "$OUT"
cp -a "$UGOS_DIR/package/." "$WORK/"

# 1. 静态前端交给 UGOS 系统 Web 网关托管；后端 Go 服务提供 /api 接口。
mkdir -p "$WORK/rootfs_common/www"
cp -a "$ROOT/internal/webui/dist/." "$WORK/rootfs_common/www/"

# 2. 交叉编译 amd64 / arm64 后端（CGO 关闭，单文件可执行）。
for arch in amd64 arm64; do
  mkdir -p "$WORK/rootfs_${arch}/bin"
  echo "Building linux/${arch} ..."
  (cd "$ROOT" && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" \
    go build -trimpath -ldflags "-s -w" -o "$WORK/rootfs_${arch}/bin/qidianpansou" ./cmd/server)
  chmod 0755 "$WORK/rootfs_${arch}/bin/qidianpansou"
done
find "$WORK/rootfs_common/www" -type f -exec chmod 0644 {} +
find "$WORK/rootfs_common/www" -type d -exec chmod 0755 {} +
chmod 0644 "$WORK/rootfs_common/icon.png"
chmod 0644 "$WORK/project.yaml"

# 3. 校验并打包。ugcli 会在当前目录生成 build_dir/pkgs/upk/*.upk。
cd "$WORK"
"$UGCLI" check
"$UGCLI" pack --arch all --build "$BUILD" --product-series nasync

# 4. 收集产物，保留包内文件名并生成 SHA256SUMS。
mkdir -p "$OUT"
cp -a "$WORK/build_dir/pkgs/upk/." "$OUT/"
(cd "$OUT" && sha256sum ./*.upk | tee SHA256SUMS.txt)
echo "UPK output: $OUT"
