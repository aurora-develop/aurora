# syntax=docker/dockerfile:1.7
#
# 构建加速要点(按收益排序):
#   1. 编译阶段跑在 $BUILDPLATFORM 上,再用 GOOS/GOARCH 交叉编译 —
#      arm64 镜像不再走 QEMU 模拟,多架构构建从十几分钟降到 1 分钟级。
#   2. go.mod/go.sum 单独一层 + cache mount(id=gomod),依赖不变时零下载。
#   3. go build 复用 cache mount(id=gobuild),只重编改动包。
#   4. .dockerignore 剔除 testdata/*.b64/docs 等非编译输入,减少上下文
#      体积,也避免改文档就废掉 COPY 层缓存。
#   5. COPY --link 让运行镜像层可以并行/复用。
#
# 用法:
#   docker buildx build --platform linux/amd64,linux/arm64 -t aurora .
#   DOCKER_BUILDKIT=1 docker build -t aurora .
ARG GO_VERSION=1.27.5

# ---- 阶段 1: 编译(原生架构上交叉编译)----
FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-alpine AS build
WORKDIR /src

# 固定工具链与模块缓存路径,避免隐式联网下载 toolchain
ENV CGO_ENABLED=0 \
    GOTOOLCHAIN=local \
    GOFLAGS=-mod=readonly \
    GOMODCACHE=/go/pkg/mod \
    GOCACHE=/root/.cache/go-build

# 1) 先拷贝 module 清单(几乎不变,缓存命中率最高)
COPY go.mod go.sum ./
RUN --mount=type=cache,id=gomod,target=/go/pkg/mod,sharing=locked \
    go mod download

# 2) 再拷贝源码(改动频繁,单独成层)
COPY . .

# buildx 多架构构建时注入 TARGETOS / TARGETARCH
ARG TARGETOS TARGETARCH

# 3) 交叉编译:静态二进制 + 复用编译缓存
RUN --mount=type=cache,id=gomod,target=/go/pkg/mod,sharing=locked \
    --mount=type=cache,id=gobuild,target=/root/.cache/go-build,sharing=locked \
    GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -trimpath -buildvcs=false \
      -ldflags='-s -w -buildid=' -o /out/aurora .

# ---- 阶段 2: 运行镜像(distroless,~2MB,无 shell)----
FROM gcr.io/distroless/static-debian12:nonroot
COPY --link --from=build /out/aurora /aurora
EXPOSE 8080
# hadolint ignore=DL3066
USER nonroot:nonroot
ENTRYPOINT ["/aurora"]
