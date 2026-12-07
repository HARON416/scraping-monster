SHELL := /bin/bash
VITE_PORT ?= 9245
VITE_URL := http://127.0.0.1:$(VITE_PORT)
WAILS_VERSION := v3.0.0-beta.34
WAILS3 ?= $(CURDIR)/.tools/bin/wails3
VITE_FLAGS ?=
export VITE_PORT VITE_FLAGS

.PHONY: dev dev-build dev-frontend dev-run build

# Wails watches Go files; Vite reloads frontend changes.
dev:
	@if ! command -v '$(WAILS3)' >/dev/null 2>&1; then \
	  if [ '$(WAILS3)' != '$(CURDIR)/.tools/bin/wails3' ]; then echo 'Wails CLI not found: $(WAILS3)' >&2; exit 1; fi; \
	  echo 'Installing Wails CLI $(WAILS_VERSION)...'; \
	  mkdir -p .tools/bin; CGO_ENABLED=0 GOBIN='$(CURDIR)/.tools/bin' go install github.com/wailsapp/wails/v3/cmd/wails3@$(WAILS_VERSION); \
	fi
	@if [ ! -d frontend/node_modules ]; then npm --prefix frontend ci; fi
	@if [ ! -f frontend/dist/index.html ]; then npm --prefix frontend run build; fi
	$(WAILS3) dev -config ./dev-config.yml -port $(VITE_PORT)

dev-build:
	@mkdir -p bin
	go build -buildvcs=false -tags desktop -o bin/mapscout-dev .

dev-frontend:
	@cd frontend && exec node node_modules/vite/bin/vite.js --host 127.0.0.1 --port $(VITE_PORT) --strictPort $(VITE_FLAGS)

dev-run:
	@set -eu; \
	ready=0; for i in $$(seq 1 60); do \
	  if curl --silent --fail --output /dev/null '$(VITE_URL)/'; then ready=1; break; fi; \
	  sleep 1; \
	done; \
	if [ "$$ready" -ne 1 ]; then echo 'Timed out waiting for Vite.' >&2; exit 1; fi; \
	exec ./bin/mapscout-dev

build:
	mkdir -p bin
	npm --prefix frontend ci
	npm --prefix frontend run build
	go build -buildvcs=false -tags desktop -o bin/mapscout .
