# syntax=docker/dockerfile:1
#
# 风控平台 Go 服务镜像（docs/risk-platform.md）：risk-decision、risk-admin、risk-ingest 三个二进制同一个镜像，
# compose 里用 command 区分。与主服务同一个 Go 模块，但只编译 ./services/risk/cmd/...。
#
# zen-go 是 Rust 引擎的 CGO 绑定，静态库按 glibc 编译 —— 所以这里用 Debian 而不是 Alpine，
# 运行阶段也是 Debian slim（同一个 glibc 大版本）。
#
#   docker build -f deploy/docker/risk.Dockerfile -t aegis-risk --build-arg GOPROXY=https://goproxy.cn,direct .
#
# Go 固定在 1.26.10：1.26.11 起 cmd/go 拒绝模块缓存里带 LTO 位码段（.llvmbc）的静态库，
# 而 zen-go v0.20.0 的 libzen_ffi.a 带着这个段，构建会报 disallowed LTO section。
# 等 zen-go 发布不带位码的静态库以后再放开补丁版本。
FROM golang:1.26.10-bookworm AS build
WORKDIR /app
ARG GOPROXY=https://proxy.golang.org,direct
ARG VERSION=dev
ENV GOPROXY=${GOPROXY} CGO_ENABLED=1 GOFLAGS=-buildvcs=false

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod,sharing=locked \
    go mod download

COPY api ./api
COPY pkg ./pkg
COPY services ./services
RUN --mount=type=cache,target=/go/pkg/mod,sharing=locked \
    --mount=type=cache,target=/root/.cache/go-build,id=go-build-risk,sharing=locked \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/ \
      ./services/risk/cmd/risk-decision ./services/risk/cmd/risk-admin ./services/risk/cmd/risk-ingest

FROM debian:bookworm-slim
# Debian 软件源镜像（如 mirrors.aliyun.com）：境内节点连官方源很慢，留空用官方源
ARG DEBIAN_MIRROR=
RUN if [ -n "${DEBIAN_MIRROR}" ]; then sed -i "s#deb.debian.org#${DEBIAN_MIRROR}#g" /etc/apt/sources.list.d/debian.sources; fi \
    && apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates tzdata \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd -r -g 10001 risk && useradd -r -u 10001 -g risk -d /var/lib/aegis-risk risk \
    && mkdir -p /var/lib/aegis-risk && chown risk:risk /var/lib/aegis-risk
COPY --from=build /out/ /usr/local/bin/
USER risk
ENV RISK_SPOOL_DIR=/var/lib/aegis-risk
# 8890 Kitex（risk-decision）、8891 HTTP（risk-admin）、8892 健康检查（risk-decision）
EXPOSE 8890 8891 8892
CMD ["/usr/local/bin/risk-decision"]
