#!/usr/bin/env bash
# 聚合网盘搜索（juhe-pan-search）一键安装脚本
#
# 用法：
#   sudo bash install.sh            # Linux 原生安装（systemd 服务，默认端口 8080）
#   sudo bash install.sh docker     # 使用 Docker Compose 一键部署（默认端口 8080）
#   sudo bash install.sh uninstall  # 卸载原生安装的程序与 systemd 服务（保留数据）
#
# 可选环境变量：
#   PORT=8520  自定义访问端口
#   VERSION=1.0.1  指定版本（默认 latest）
#   DATA_DIR=/path  原生安装的数据目录（默认 /var/lib/juhe-pan-search）
#   INSTALL_DIR=/path  原生程序目录（默认 /opt/juhe-pan-search）

set -euo pipefail

REPO="kaixin88/juhe-pan-search"
APP_NAME="juhe-pan-search"
INSTALL_DIR="${INSTALL_DIR:-/opt/juhe-pan-search}"
DATA_DIR="${DATA_DIR:-/var/lib/juhe-pan-search}"
COMPOSE_DIR="${COMPOSE_DIR:-/opt/juhe-pan-search}"
PORT="${PORT:-8080}"
HOST="${HOST:-0.0.0.0}"
TZ="${TZ:-Asia/Shanghai}"
SERVICE_NAME="${SERVICE_NAME:-juhe-pan-search}"
SERVICE_USER="${SERVICE_USER:-juhe-pan-search}"
MODE="${1:-native}"

log()  { printf '\033[1;32m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m[!]\033[0m %s\n' "$*"; }
die()  { printf '\033[1;31m[x]\033[0m %s\n' "$*" >&2; exit 1; }

need_root() {
  if [ "$(id -u)" -eq 0 ]; then return 0; fi
  if command -v sudo >/dev/null 2>&1; then
    if [ -f "$0" ]; then
      log "需要管理员权限，正在通过 sudo 继续..."
      exec sudo -E bash "$0" "$@"
    fi
    die "请先下载脚本到本地，再用 sudo bash 运行。"
  fi
  die "请使用 root 用户运行本脚本。"
}

ensure_curl() {
  command -v curl >/dev/null 2>&1 || die "缺少 curl，请先安装 curl 后重试。"
}

release_url() {
  local arch="$1"
  local file="${APP_NAME}-linux-${arch}"
  if [ -z "${VERSION:-}" ] || [ "${VERSION}" = "latest" ]; then
    printf 'https://github.com/%s/releases/latest/download/%s' "$REPO" "$file"
  else
    local ver="${VERSION#v}"
    printf 'https://github.com/%s/releases/download/v%s/%s' "$REPO" "$ver" "$file"
  fi
}

install_native() {
  need_root "$@"
  ensure_curl
  command -v systemctl >/dev/null 2>&1 || die "未检测到 systemd，无法安装为系统服务。可改用：sudo bash $0 docker"
  systemctl show-environment >/dev/null 2>&1 || die "当前系统未运行 systemd，无法安装为 system服务。容器环境请改用：sudo bash $0 docker"

  local arch
  case "$(uname -m)" in
    x86_64|amd64)  arch="amd64" ;;
    aarch64|arm64) arch="arm64" ;;
    *) die "仅支持 x86_64 / aarch64 架构，当前为：$(uname -m)" ;;
  esac

  local url tmp
  url="$(release_url "$arch")"
  log "下载 Linux ${arch} 程序：${url}"
  tmp="$(mktemp)"
  trap 'rm -f "${tmp:-}"' EXIT
  curl -fL --retry 3 --connect-timeout 20 --max-time 300 -o "$tmp" "$url" \
    || die "下载失败，请检查网络后重试（或指定 VERSION 环境变量）。"
  [ -s "$tmp" ] || die "下载的文件为空：${url}"

  install -d -m 0755 "$INSTALL_DIR"
  install -m 0755 "$tmp" "${INSTALL_DIR}/${APP_NAME}"

  if ! id -u "$SERVICE_USER" >/dev/null 2>&1; then
    if command -v useradd >/dev/null 2>&1; then
      useradd --system --user-group --home-dir "$DATA_DIR" --shell "$(command -v nologin || printf '/sbin/nologin')" "$SERVICE_USER"
    elif command -v adduser >/dev/null 2>&1; then
      adduser -S -H -h "$DATA_DIR" -s /sbin/nologin "$SERVICE_USER"
    else
      die "无法创建系统用户，请先安装 shadow/useradd。"
    fi
  fi

  install -d -m 0750 -o "$SERVICE_USER" -g "$SERVICE_USER" "$DATA_DIR"

  log "写入 systemd 服务：/etc/systemd/system/${SERVICE_NAME}.service"
  cat > "/etc/systemd/system/${SERVICE_NAME}.service" <<EOF
[Unit]
Description=Juhe Pan Search - 多网盘聚合搜索
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=${SERVICE_USER}
Group=${SERVICE_USER}
WorkingDirectory=${INSTALL_DIR}
Environment="HOST=${HOST}"
Environment="PORT=${PORT}"
Environment="TZ=${TZ}"
Environment="DATA_DIR=${DATA_DIR}"
Environment="DB_PATH=${DATA_DIR}/juhe.db"
Environment="CACHE_DIR=${DATA_DIR}/cache"
ExecStart=${INSTALL_DIR}/${APP_NAME}
Restart=on-failure
RestartSec=3
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=${DATA_DIR}

[Install]
WantedBy=multi-user.target
EOF

  systemctl daemon-reload
  systemctl enable "$SERVICE_NAME" >/dev/null 2>&1 || true
  systemctl restart "$SERVICE_NAME"

  log "等待服务启动..."
  local ok=0 i
  for i in $(seq 1 30); do
    if curl -fsS --max-time 2 "http://127.0.0.1:${PORT}/api/v1/health" >/dev/null 2>&1; then
      ok=1
      break
    fi
    sleep 1
  done

  local ip
  ip="$(hostname -I 2>/dev/null | awk '{print $1}' || true)"
  [ -n "$ip" ] || ip="<服务器IP>"

  printf '\n'
  if [ "$ok" -eq 1 ]; then
    log "安装完成，服务已启动。"
  else
    warn "服务已安装，但健康检查暂未通过，请运行：journalctl -u ${SERVICE_NAME} -n 100 --no-pager 查看日志。"
  fi
  cat <<EOF
访问地址：http://${ip}:${PORT}/
初始管理密码文件：${DATA_DIR}/initial_password.txt
查看初始密码：sudo cat ${DATA_DIR}/initial_password.txt
查看运行日志：sudo journalctl -u ${SERVICE_NAME} -f
升级到最新版：重新执行本安装脚本
卸载（保留数据）：sudo bash $0 uninstall
EOF
}

install_docker() {
  need_root "$@"
  ensure_curl
  command -v docker >/dev/null 2>&1 || die "未检测到 Docker。请先安装 Docker / Container Station 等，或改走 Linux 原生安装：sudo bash $0"

  local compose_cmd=()
  if docker compose version >/dev/null 2>&1; then
    compose_cmd=(docker compose)
  elif command -v docker-compose >/dev/null 2>&1; then
    compose_cmd=(docker-compose)
  else
    die "未检测到 Docker Compose（docker compose 或 docker-compose），请先安装 Compose 插件。"
  fi

  install -d -m 0755 "$COMPOSE_DIR"
  local compose_file="${COMPOSE_DIR}/docker-compose.yml"
  if [ ! -f "$compose_file" ]; then
    log "下载 docker-compose.yml 到 ${compose_file}"
    curl -fsSL --retry 3 "https://raw.githubusercontent.com/${REPO}/main/docker-compose.yml" -o "$compose_file" \
      || die "下载 docker-compose.yml 失败，请检查网络。"
  else
    log "使用已有的 ${compose_file}"
  fi

  if [ ! -f "${COMPOSE_DIR}/.env" ]; then
    cat > "${COMPOSE_DIR}/.env" <<EOF
PORT=${PORT}
TZ=${TZ}
EOF
  fi

  log "拉取镜像并启动容器（端口 ${PORT}）..."
  (cd "$COMPOSE_DIR" && PORT="$PORT" TZ="$TZ" "${compose_cmd[@]}" up -d)

  local ok=0 i
  for i in $(seq 1 30); do
    if curl -fsS --max-time 2 "http://127.0.0.1:${PORT}/api/v1/health" >/dev/null 2>&1; then
      ok=1
      break
    fi
    sleep 1
  done

  local ip
  ip="$(hostname -I 2>/dev/null | awk '{print $1}' || true)"
  [ -n "$ip" ] || ip="<NAS或服务器IP>"

  printf '\n'
  if [ "$ok" -eq 1 ]; then
    log "部署完成，容器已启动。"
  else
    warn "容器已创建，但健康检查暂未通过，请运行：cd ${COMPOSE_DIR} && ${compose_cmd[*]} logs -n 100 查看日志。"
  fi
  cat <<EOF
访问地址：http://${ip}:${PORT}/
初始管理密码文件（宿主机）：${COMPOSE_DIR}/data/initial_password.txt
查看初始密码：sudo cat ${COMPOSE_DIR}/data/initial_password.txt
查看运行日志：cd ${COMPOSE_DIR} && ${compose_cmd[*]} logs -f
更新镜像：cd ${COMPOSE_DIR} && ${compose_cmd[*]} pull && ${compose_cmd[*]} up -d
EOF
}

uninstall_native() {
  need_root "$@"
  if command -v systemctl >/dev/null 2>&1; then
    systemctl disable --now "$SERVICE_NAME" >/dev/null 2>&1 || true
  fi
  rm -f "/etc/systemd/system/${SERVICE_NAME}.service"
  rm -f "${INSTALL_DIR}/${APP_NAME}"
  if command -v systemctl >/dev/null 2>&1; then
    systemctl daemon-reload >/dev/null 2>&1 || true
  fi
  log "已卸载程序和 systemd 服务；数据目录仍然保留：${DATA_DIR}"
  log "如需彻底清理，请手动删除该目录。"
}

case "$MODE" in
  native|"") install_native "$@" ;;
  docker)   install_docker "$@" ;;
  uninstall) uninstall_native "$@" ;;
  -h|--help|help)
    cat <<EOF
聚合网盘搜索一键安装脚本

用法：
  sudo bash install.sh             Linux 原生安装（systemd，默认端口 8080）
  sudo bash install.sh docker      使用 Docker Compose 部署（默认端口 8080）
  sudo bash install.sh uninstall   卸载原生程序与服务（保留数据）

环境变量：
  PORT=8520        自定义端口
  VERSION=1.0.1    指定版本号（默认 latest）
  DATA_DIR=...     原生安装数据目录（默认 /var/lib/juhe-pan-search）
  INSTALL_DIR=...  原生安装程序目录（默认 /opt/juhe-pan-search）
EOF
    ;;
  *) die "未知参数：$MODE。使用 --help 查看用法。" ;;
esac