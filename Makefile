ZVEC_VERSION ?= v0.8.0
BIN_DIR := bin
BINARY := $(BIN_DIR)/md-server
INSTALL_DIR ?= /usr/local/md-server

.PHONY: build build-all web-install web-build web-dev install install-only run test tidy fetch-lib clean

build:
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 go build -o $(BINARY) ./cmd/md-server

web-install:
	cd web && pnpm install

web-build:
	@if [ ! -d web/node_modules ]; then cd web && pnpm install; fi
	cd web && pnpm build

web-dev:
	cd web && pnpm dev

build-all: web-build build

# 以当前用户编译最新前后端并准备依赖，仅在写入 $(INSTALL_DIR) 权限不足时自动使用 sudo
install: build-all
	@if [ ! -d lib ] || [ -z "$$(find lib -maxdepth 2 \( -name 'libzvec_c_api.so' -o -name 'libzvec_c_api.dylib' -o -name 'zvec_c_api.dll' \) 2>/dev/null)" ]; then \
		$(MAKE) fetch-lib; \
	fi
	@$(MAKE) install-only INSTALL_DIR="$(INSTALL_DIR)"

# 仅复制已编译产物与依赖到 $(INSTALL_DIR)（不触发重新编译）
install-only:
	@if [ ! -x "$(BINARY)" ]; then echo "error: $(BINARY) not found, run 'make build-all' first" >&2; exit 1; fi
	@if [ ! -f "web/dist/index.html" ]; then echo "error: web/dist/index.html not found, run 'make web-build' first" >&2; exit 1; fi
	@if [ ! -d "lib" ]; then echo "error: lib/ not found, run 'make fetch-lib' first" >&2; exit 1; fi
	@SUDO=""; \
	if [ -e "$(INSTALL_DIR)" ]; then \
		[ -w "$(INSTALL_DIR)" ] || SUDO="sudo"; \
	else \
		[ -w "$$(dirname "$(INSTALL_DIR)")" ] || SUDO="sudo"; \
	fi; \
	$$SUDO install -d "$(INSTALL_DIR)" "$(INSTALL_DIR)/web" && \
	$$SUDO install -m 0755 "$(BINARY)" "$(INSTALL_DIR)/md-server" && \
	$$SUDO rm -rf "$(INSTALL_DIR)/lib" "$(INSTALL_DIR)/web/dist" && \
	$$SUDO cp -R lib "$(INSTALL_DIR)/lib" && \
	$$SUDO cp -R web/dist "$(INSTALL_DIR)/web/dist"
	@echo "Installed md-server to $(INSTALL_DIR):"
	@echo "  binary:   $(INSTALL_DIR)/md-server"
	@echo "  lib:      $(INSTALL_DIR)/lib"
	@echo "  web dist: $(INSTALL_DIR)/web/dist"
	@if command -v systemctl >/dev/null 2>&1 && systemctl --user is-active --quiet md-server.service 2>/dev/null; then \
		echo "Restarting user systemd service md-server.service..."; \
		systemctl --user restart md-server.service; \
	fi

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
