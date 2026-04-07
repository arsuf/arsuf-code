# Arsuf Code — Makefile
# ============================================================================

BINARY_NAME = arsuf
GO_CMD = go
GO_BUILD = $(GO_CMD) build
GO_TEST = $(GO_CMD) test
GO_VET = $(GO_CMD) vet
GO_MOD = $(GO_CMD) mod

# 版本信息
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
BUILD_TIME = $(shell date -u '+%Y-%m-%d_%H:%M:%S')
LDFLAGS = -ldflags="-s -w -X main.version=$(VERSION) -X main.buildTime=$(BUILD_TIME)"

.PHONY: all build build-linux build-darwin run run-web test test-short test-cover vet deps docker-build docker-run clean help

all: build

build:
	$(GO_BUILD) $(LDFLAGS) -o $(BINARY_NAME) ./cmd/main.go

build-linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO_BUILD) $(LDFLAGS) -o $(BINARY_NAME)-linux-amd64 ./cmd/main.go

build-darwin:
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 $(GO_BUILD) $(LDFLAGS) -o $(BINARY_NAME)-darwin-arm64 ./cmd/main.go

run: build
	./$(BINARY_NAME)

run-web: build
	./$(BINARY_NAME) --web

test:
	$(GO_TEST) ./... -v

test-short:
	$(GO_TEST) ./... -short

test-cover:
	$(GO_TEST) ./... -cover -coverprofile=coverage.out
	$(GO_CMD) tool cover -html=coverage.out -o coverage.html
	@echo "覆盖率报告: coverage.html"

vet:
	$(GO_VET) ./...

deps:
	$(GO_MOD) download
	$(GO_MOD) tidy

docker-build:
	docker build -t arsuf-code:$(VERSION) .

docker-run:
	docker run -p 3456:3456 -e ANTHROPIC_API_KEY=$(ANTHROPIC_API_KEY) arsuf-code:$(VERSION) --web

clean:
	rm -f $(BINARY_NAME) $(BINARY_NAME)-linux-amd64 $(BINARY_NAME)-darwin-arm64
	rm -f coverage.out coverage.html

help:
	@echo "Arsuf Code 构建命令:"
	@echo ""
	@echo "  make build        - 构建二进制"
	@echo "  make run          - 构建并运行（REPL 模式）"
	@echo "  make run-web      - 构建并运行（Web UI 模式）"
	@echo "  make test         - 运行全部测试"
	@echo "  make test-cover   - 运行测试并生成覆盖率报告"
	@echo "  make vet          - 代码静态检查"
	@echo "  make deps         - 下载并整理依赖"
	@echo "  make docker-build - 构建 Docker 镜像"
	@echo "  make docker-run   - 运行 Docker 容器"
	@echo "  make clean        - 清理构建产物"
	@echo "  make help         - 显示此帮助"