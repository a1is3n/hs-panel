# hs-panel build and development tasks.
# The dev targets only ever talk to the throwaway Headscale in dev/.

GO        ?= go
VERSION   ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS   := -s -w -X main.version=$(VERSION)
DEV_DIR   ?= dev
UI_DIST   := internal/webui/dist
GITLEAKS  := ghcr.io/gitleaks/gitleaks:v8.30.1

.PHONY: all build web web-deps test test-go test-web test-integration test-clients test-e2e lint fmt secrets-scan \
        dev-up dev-down dev-seed dev-reset dev-run clean

all: lint test build

## build: web UI + Go binary (bin/hs-panel)
build: web
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o bin/hs-panel ./cmd/hs-panel

web-deps:
	cd web && npm ci --no-audit --no-fund

## web: build the SPA and copy it into the Go embed directory
web: web-deps
	cd web && npm run build
	find $(UI_DIST) -mindepth 1 ! -name .gitkeep -delete
	cp -R web/build/. $(UI_DIST)/

## test: unit tests (Go + web type check). Needs no Headscale.
test: test-go test-web

test-go:
	$(GO) test -race -count=1 ./...

test-web: web-deps
	cd web && npm run check && npm run test:unit

## test-integration: tests against the dev Headscale (make dev-up dev-seed first)
test-integration:
	HS_PANEL_IT_GRPC_ADDR=127.0.0.1:15443 \
	HS_PANEL_IT_HTTP_URL=http://127.0.0.1:18080 \
	HS_PANEL_IT_DEBUG_URL=http://127.0.0.1:19091 \
	HS_PANEL_IT_API_KEY_FILE=$(abspath $(DEV_DIR))/.secrets/api_key \
	HS_PANEL_IT_DB=$(abspath $(DEV_DIR))/data/db.sqlite \
	$(GO) test -tags integration -count=1 -p 1 ./internal/headscale/... ./internal/server/... ./internal/poller/...

## test-clients: real Tailscale clients go offline and online (starts dev/clients.sh)
test-clients:
	$(DEV_DIR)/clients.sh up
	HS_PANEL_IT_CLIENTS=1 $(MAKE) test-integration

## test-e2e: Playwright smoke tests against the built panel + dev Headscale
test-e2e: build
	$(DEV_DIR)/e2e.sh

lint:
	@test -z "$$(gofmt -l . | grep -v '^web/')" || { gofmt -l . | grep -v '^web/'; echo 'gofmt needed'; exit 1; }
	$(GO) vet ./...
	$(GO) run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...

fmt:
	gofmt -w cmd internal

## secrets-scan: gitleaks over the working tree and git history
secrets-scan:
	git log -p --all --no-color | docker run --rm -i -v "$(CURDIR)/.gitleaks.toml:/gitleaks.toml:ro" \
		$(GITLEAKS) stdin --config /gitleaks.toml --redact --no-banner
	docker run --rm -v "$(CURDIR):/repo:ro" $(GITLEAKS) dir /repo --config /repo/.gitleaks.toml --redact --no-banner

dev-up:
	mkdir -p $(DEV_DIR)/data
	docker compose -f $(DEV_DIR)/docker-compose.yml up -d

dev-down:
	docker compose -f $(DEV_DIR)/docker-compose.yml down

dev-seed:
	$(DEV_DIR)/seed.sh

## dev-reset: wipe the dev Headscale's data and reseed
dev-reset: dev-down
	rm -rf -- "$(abspath $(DEV_DIR))/data" "$(abspath $(DEV_DIR))/.secrets"
	$(MAKE) dev-up dev-seed

## dev-run: run the panel against the dev Headscale on 127.0.0.1:8480
dev-run:
	$(GO) run ./cmd/hs-panel -config $(DEV_DIR)/panel.yaml serve

clean:
	rm -rf bin web/build web/.svelte-kit
	find $(UI_DIST) -mindepth 1 ! -name .gitkeep -delete
