#!/bin/sh
set -e

DATA_DIR="${DATA_DIR:-/app/data}"
CACHE_DIR="${CACHE_DIR:-$DATA_DIR/cache}"

# If running as root (typical on NAS bind mounts owned by root), fix ownership
# of the data dirs then drop privileges to app (uid 100) via su-exec.
if [ "$(id -u)" = "0" ]; then
  mkdir -p "$DATA_DIR" "$CACHE_DIR" 2>/dev/null || true
  chown -R app:app "$DATA_DIR" 2>/dev/null || true
  exec su-exec app:app /app/juhe-pan-search
fi

exec /app/juhe-pan-search
