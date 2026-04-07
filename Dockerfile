# ============================================================================
# Arsuf Code — 多阶段构建 Dockerfile
# ============================================================================
# 构建: docker build -t arsuf-code .
# 运行: docker run -p 3456:3456 -e ANTHROPIC_API_KEY=sk-xxx arsuf-code --web
# ============================================================================

# ---- 阶段 1: 构建 ----
FROM golang:1.25-alpine AS builder

# 安装构建依赖
RUN apk add --no-cache git ca-certificates

WORKDIR /build

# 先复制依赖文件，利用 Docker 缓存层
COPY go.mod go.sum ./
RUN go mod download

# 复制源码并构建
COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
    -ldflags="-s -w" \
    -o /build/arsuf \
    ./cmd/main.go

# ---- 阶段 2: 运行 ----
FROM alpine:3.21

# 安装运行时依赖
RUN apk add --no-cache \
    ca-certificates \
    git \
    bash \
    curl \
    grep \
    findutils \
    && adduser -D -h /home/arsuf arsuf

# 从构建阶段复制二进制
COPY --from=builder /build/arsuf /usr/local/bin/arsuf

# 创建工作目录和配置目录
RUN mkdir -p /home/arsuf/.arsuf /workspace && \
    chown -R arsuf:arsuf /home/arsuf /workspace

# 切换到非 root 用户
USER arsuf
WORKDIR /workspace

# 默认端口
EXPOSE 3456

# 健康检查
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
    CMD curl -f http://localhost:3456/health || exit 1

# 默认启动 Web UI 模式
ENTRYPOINT ["arsuf"]
CMD ["--web", "--web-port", "3456", "--sandbox-dir", "/workspace", "--no-sandbox"]
