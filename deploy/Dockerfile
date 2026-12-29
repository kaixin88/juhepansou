# Multi-stage Dockerfile supporting multi-arch builds (linux/amd64 + linux/arm64)
# for NAS deployments (Synology / QNAP / fnOS / Unraid / TrueNAS / Raspberry Pi / ARM NAS).
#
# 可选构建参数（国内网络可直接使用镜像加速前缀与 APK 镜像）：
#   docker build --build-arg REGISTRY=docker.fnnas.com/library/ \
#                --build-arg APK_MIRROR=mirrors.aliyun.com \
#                -f deploy/Dockerfile -t juhe-pan-search:latest .

ARG REGISTRY=docker.io/library/
ARG NODE_IMAGE=node:22-alpine
ARG GO_VERSION=1.26-alpine
ARG ALPINE_VERSION=3.21

# ---- Stage 1: Build Vue 3 + Tailwind Web UI ----
# 构建阶段固定跑在构建机架构上，多架构发布时避免前端在 QEMU 下重复构建
FROM --platform=$BUILDPLATFORM ${REGISTRY}${NODE_IMAGE} AS web-builder
WORKDIR /src/web
COPY web/package*.json ./
RUN npm ci --no-audit --no-fund || npm install --no-audit --no-fund
COPY web/ ./
# Vite outputs compiled assets to /src/internal/webui/dist
RUN mkdir -p /src/internal/webui/dist && npm run build

# ---- Stage 2: Build Go static binary (pure Go, CGO disabled) ----
FROM --platform=$BUILDPLATFORM ${REGISTRY}golang:${GO_VERSION} AS go-builder
ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG GOPROXY=https://goproxy.cn,direct
ARG APK_MIRROR=""

RUN if [ -n "${APK_MIRROR}" ]; then sed -i "s#https://dl-cdn.alpinelinux.org#http://${APK_MIRROR}#g" /etc/apk/repositories; fi \
    && apk add --no-cache ca-certificates tzdata

WORKDIR /src
ENV CGO_ENABLED=0 GOPROXY=${GOPROXY} GOTOOLCHAIN=local

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY catalog/ ./catalog/
# Use the freshly built Web UI dist from stage 1
COPY --from=web-builder /src/internal/webui/dist ./internal/webui/dist

RUN GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/juhe-pan-search ./cmd/server

# ---- Stage 3: Minimal runtime image ----
FROM ${REGISTRY}alpine:${ALPINE_VERSION}
ARG APK_MIRROR=""
ARG APP_VERSION=1.2.0
RUN if [ -n "${APK_MIRROR}" ]; then sed -i "s#https://dl-cdn.alpinelinux.org#http://${APK_MIRROR}#g" /etc/apk/repositories; fi \
    && apk add --no-cache ca-certificates tzdata su-exec sqlite \
    && addgroup -S -g 101 app && adduser -S -D -H -u 100 -G app app \
    && mkdir -p /app/data/cache \
    && chown -R app:app /app

WORKDIR /app
COPY --from=go-builder /out/juhe-pan-search /app/juhe-pan-search
COPY deploy/entrypoint.sh /app/entrypoint.sh
RUN echo "${APP_VERSION}" > /app/VERSION \
    && chmod +x /app/entrypoint.sh && chown app:app /app/entrypoint.sh /app/VERSION

ENV HOST=0.0.0.0 \
    PORT=8080 \
    DATA_DIR=/app/data \
    CACHE_DIR=/app/data/cache \
    DB_PATH=/app/data/juhe.db \
    TZ=Asia/Shanghai \
    JUHE_EDITION=docker \
    JUHE_STAGED_UPDATE=1

VOLUME ["/app/data"]
EXPOSE 8080

# Keep default as root so entrypoint can chown bind-mounted /app/data on NAS,
# then drop privileges to app via su-exec. Override with `--user 100:101` if desired.
ENTRYPOINT ["/app/entrypoint.sh"]
