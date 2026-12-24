VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
GIT_COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
BUILD_DATE ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")

LDFLAGS := -X 'main.Version=$(VERSION)' \
           -X 'main.GitCommit=$(GIT_COMMIT)' \
           -X 'main.BuildDate=$(BUILD_DATE)'

# Skill assets contain illustrative Go snippets, not buildable module packages.
GO_PACKAGES := ./api/... ./cmd/... ./internal/... ./examples/tui

.PHONY: all build test-web-plugins test test-mutations vet lint e2e e2e-multiplexers clean install web web-check web-lint web-mock web-example

WEB_EXAMPLE_OUT ?= $(CURDIR)/dist/session-board

all: build

# The binary embeds the browser client, so a build builds it first.
build: web
	go build -ldflags "$(LDFLAGS)" -o muxsy ./cmd/muxsy

# web/ is the browser client: React built by Vite into internal/webui/dist.
web/node_modules/.package-lock.json: web/package-lock.json
	cd web && npm ci --no-audit --no-fund

web: web/node_modules/.package-lock.json
	cd web && npm run build && npm run build:adapter

test-web-plugins: web/node_modules/.package-lock.json
	cd web && npx --no-install vite build --mode unbundled
	cd e2e && tests=$$(awk '/^func Test/ {sub(/\(.*/, "", $$2); print $$2}' web/files_test.go web/changes_test.go web/annotations_test.go web/unbundled_test.go | paste -sd '|' -) && \
		MUXSY_E2E_UNBUNDLED=1 GOFLAGS=-tags=muxsy_unbundled go test -count=1 -parallel 2 -run "^($$tests)$$" ./web

web-example: web/node_modules/.package-lock.json
	cd web && npm run build:client -- --mode board --outDir "$(abspath $(WEB_EXAMPLE_OUT))"
	cp examples/web/index.html examples/web/board.css "$(WEB_EXAMPLE_OUT)/"

web-mock: web/node_modules/.package-lock.json
	cd web && npm run dev -- --mode mock --host 127.0.0.1 --port 5174 --strictPort

web-check: web/node_modules/.package-lock.json
	cd web && npm run check
	@out=$$(mktemp -d); trap 'rm -r "$$out"' EXIT; \
		(cd web && npm run build:adapter -- --outDir "$$out" && npm run build:client -- --outDir "$$out") && \
		cmp "$$out/muxsy-agent-state.js" internal/agents/pi/bundled/muxsy-agent-state.js && \
		node --input-type=module -e 'import assert from "node:assert/strict"; import { pathToFileURL } from "node:url"; const client = await import(pathToFileURL(process.argv[1])); assert.deepEqual(Object.keys(client).sort(), ["BrowserClient", "PROTOCOL", "Refused", "RpcError", "takePairCode"]);' "$$out/muxsy-client.js"

web-lint: web/node_modules/.package-lock.json
	cd web && npm run lint

test:
	go test $(GO_PACKAGES)

test-mutations: web/node_modules/.package-lock.json
	python3 -B -m unittest discover -v -s verification/mutations

vet:
	go vet $(GO_PACKAGES)

# anti-slop-go's go/analysis rules: the standalone binary
# reads no config file, so every rule runs. hook and luatypes are the Lua
# boundary, where reflect decodes init.lua and describes its types.
ANTISLOP_VERSION := v1.5.0
ANTISLOP := go run github.com/JacobJNilsson/anti-slop-go/cmd/antislop@$(ANTISLOP_VERSION)
ANTISLOP_FLAGS := -noreflect.allow=github.com/napisani/muxsy/internal/hook,github.com/napisani/muxsy/internal/luatypes

lint: web-lint
	$(ANTISLOP) $(ANTISLOP_FLAGS) $(GO_PACKAGES)
	cd e2e && $(ANTISLOP) ./...

# End-to-end tests: their own module, run against the real binary, which
# embeds the web page its browser tests open. Two packages at a time: every
# sandbox runs a tmux server and a daemon.
e2e: web test-web-plugins
	cd e2e && go vet ./... && go test -count=1 -p 2 ./...

# The multiplexer matrix: each backend's checks against its real multiplexer
# and e2e/multiplexers once per multiplexer, in a container that has them
# all, so none need be installed here. MULTIPLEXERS=zellij runs one.
MULTIPLEXERS ?= tmux,zellij,wezterm
e2e-multiplexers:
	docker build -q -t muxsy-multiplexers e2e/multiplexers
	docker run --rm -v "$(CURDIR)":/src -w /src \
		-v muxsy-multiplexers-go:/home/muxsy/go -v muxsy-multiplexers-cache:/home/muxsy/.cache \
		-e MUXSY_E2E_MULTIPLEXERS=$(MULTIPLEXERS) muxsy-multiplexers sh e2e/multiplexers/run.sh

clean:
	rm -f muxsy
	find internal/webui/dist -mindepth 1 ! -name .gitkeep -delete

install: web
	go install -ldflags "$(LDFLAGS)" ./cmd/muxsy
