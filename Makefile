ZVEC_VERSION ?= v0.8.0
BIN_DIR := bin
BINARY := $(BIN_DIR)/md-server

.PHONY: build build-all web-install web-build web-dev run test tidy fetch-lib clean

build:
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 go build -o $(BINARY) ./cmd/md-server

web-install:
	cd web && pnpm install

web-build:
	cd web && pnpm build

web-dev:
	cd web && pnpm dev

build-all: web-build build

run: build
	./$(BINARY)

test:
	CGO_ENABLED=0 go test -v ./...

tidy:
	CGO_ENABLED=0 go mod tidy

# 从 zvec-go GitHub Releases 下载当前平台的 C-API 动态库到 ./lib
fetch-lib:
	@./scripts/fetch-zvec-lib.sh $(ZVEC_VERSION)

clean:
	rm -rf $(BIN_DIR)
