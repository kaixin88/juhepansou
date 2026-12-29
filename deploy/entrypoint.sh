#!/bin/sh
set -e

DATA_DIR="${DATA_DIR:-/app/data}"
CACHE_DIR="${CACHE_DIR:-$DATA_DIR/cache}"
IMAGE_VERSION="$(cat /app/VERSION 2>/dev/null || echo 0.0.0)"
STAGED_BIN="$DATA_DIR/bin/juhe-pan-search"
STAGED_VERSION="$(cat "$DATA_DIR/bin/VERSION" 2>/dev/null || echo 0.0.0)"

# One-click in-app upgrades stage a newer verified binary into the persistent
# data volume. Use it only when it is newer than the binary baked into the
# image; a freshly pulled newer image always wins.
ver_gt() {
  awk -v a="$1" -v b="$2" 'BEGIN {
    sub(/^v/, "", a); sub(/^v/, "", b);
    split(a, x, "."); split(b, y, ".");
    for (i = 1; i <= 4; i++) {
      xi = x[i] + 0; yi = y[i] + 0;
      if (xi > yi) exit 0;
      if (xi < yi) exit 1;
    }
    exit 1;
  }'
}

BIN="/app/juhe-pan-search"
if [ -x "$STAGED_BIN" ] && ver_gt "$STAGED_VERSION" "$IMAGE_VERSION"; then
  BIN="$STAGED_BIN"
fi

# If running as root (typical on NAS bind mounts owned by root), fix ownership
# of the data dirs then drop privileges to app (uid 100) via su-exec.
if [ "$(id -u)" = "0" ]; then
  mkdir -p "$DATA_DIR" "$CACHE_DIR" 2>/dev/null || true
  chown -R app:app "$DATA_DIR" 2>/dev/null || true
  exec su-exec app:app "$BIN"
fi

exec "$BIN"