VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
GIT_COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
BUILD_DATE ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")

LDFLAGS := -X 'main.Version=$(VERSION)' \
           -X 'main.GitCommit=$(GIT_COMMIT)' \
           -X 'main.BuildDate=$(BUILD_DATE)'

# Skill assets contain illustrative Go snippets, not buildable module packages.
GO_PACKAGES := ./api/... ./cmd/... ./internal/... ./examples/tui

.PHONY: all build test-web-plugins test test-mutations vet lint e2e e2e-multiplexers clean install web web-check web-lint web-mock web-example update-vendor-hash

WEB_EXAMPLE_OUT ?= $(CURDIR)/dist/session-board
WEB_EXAMPLE_ASSETS := examples/web/index.html examples/web/board.css
WEB_BUILD_BOARD := bun run build:client --mode board --outDir
WEB_INSTALL_STAMP := web/node_modules/.bun-installed

all: build

# The binary embeds the browser client, so a build builds it first.
build: web
	go build -ldflags "$(LDFLAGS)" -o muxsy ./cmd/muxsy

# web/ is the browser client: React built by Bun into internal/webui/dist.
$(WEB_INSTALL_STAMP): web/bun.lock web/package.json web/bunfig.toml
	rm -f $@
	cd web && bun --no-env-file install --frozen-lockfile
	touch $@

web: $(WEB_INSTALL_STAMP)
	cd web && bun run build && bun run build:adapter

test-web-plugins: unbundled
	cd e2e && tests=$$(awk '/^func Test/ {sub(/\(.*/, "", $$2); print $$2}' web/files_test.go web/changes_test.go web/annotations_test.go web/unbundled_test.go | paste -sd '|' -) && \
		MUXSY_E2E_UNBUNDLED=1 $(GATE) go test -count=1 -parallel 2 -run "^($$tests)$$" ./web

web-example: $(WEB_INSTALL_STAMP)
	cd web && $(WEB_BUILD_BOARD) "$(abspath $(WEB_EXAMPLE_OUT))"
	cp $(WEB_EXAMPLE_ASSETS) "$(WEB_EXAMPLE_OUT)/"

web-mock: $(WEB_INSTALL_STAMP)
	cd web && bun run dev --mode mock --host 127.0.0.1 --port 5174 --strictPort

web-check: $(WEB_INSTALL_STAMP)
	cd web && bun run check
	@out=$$(mktemp -d) && trap 'rm -r "$$out"' EXIT && \
		printf '%s\n' sentinel > "$$out/unrelated" && \
		cp $(WEB_EXAMPLE_ASSETS) "$$out/" && \
		(cd web && bun run build:adapter --outDir "$$out" && bun run build:client --outDir "$$out" && $(WEB_BUILD_BOARD) "$$out") && \
		printf '%s\n' sentinel | cmp - "$$out/unrelated" && \
		cmp examples/web/index.html "$$out/index.html" && \
		cmp examples/web/board.css "$$out/board.css" && \
		cmp "$$out/muxsy-agent-state.js" internal/agents/pi/bundled/muxsy-agent-state.js && \
		node web/tools/check-standalone-builds.mjs "$$out"

web-lint: $(WEB_INSTALL_STAMP)
	cd web && bun run lint

test:
	go test $(GO_PACKAGES)
	cd native && $(MAKE) test

update-vendor-hash:
	@set -eu; tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; \
		go mod vendor -o "$$tmp/vendor"; \
		hash=$$(nix hash path "$$tmp/vendor"); \
		awk -v hash="$$hash" ' \
			/^[[:space:]]*vendorHash = "[^"]+";/ { sub(/"[^"]+"/, "\"" hash "\""); matches++ } \
			{ print } \
			END { if (matches != 1) exit 1 } \
		' flake.nix > "$$tmp/flake.nix" || { echo "Expected one vendorHash in flake.nix" >&2; exit 1; }; \
		cmp -s flake.nix "$$tmp/flake.nix" || cp "$$tmp/flake.nix" flake.nix; \
		echo "vendorHash: $$hash"

test-mutations: $(WEB_INSTALL_STAMP)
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
	cd e2e && go vet ./... && $(ANTISLOP) ./...
	cd native && $(ANTISLOP) ./start

# In the monorepo, the end-to-end suites wait for one of the machine's test slots.
GATE ?= $(if $(wildcard $(CURDIR)/../../scripts/node_modules/effect),$(CURDIR)/../../scripts/gate.ts --)

# End-to-end tests: their own module, run against the real binary, which
# embeds the web page its browser tests open. They start some fifty thousand
# processes, so they run in a Linux container: a Mac, above all one with
# endpoint security, starts too few a second for them. ARGS runs a part, as
# `go test` takes it: make e2e ARGS='./picker -run TestQCloses -count=20'.
E2E_RUN = docker run --rm --init --shm-size 2g -v "$(CURDIR)":/src -w /src \
	-v muxsy-e2e-go:/home/muxsy/go -v muxsy-e2e-cache:/home/muxsy/.cache \
	-v /var/run/docker.sock:/var/run/docker.sock \
	--group-add $$(docker run --rm -v /var/run/docker.sock:/docker.sock muxsy-e2e stat -c %g /docker.sock) \
	-e MUXSY_E2E_IN_CONTAINER=1 -e MUXSY_E2E_TRACE

.PHONY: e2e-image e2e-native unbundled
e2e-image:
	docker build -q -t muxsy-e2e -f e2e/Dockerfile e2e >/dev/null
	@docker run --rm -u 0 -v muxsy-e2e-go:/go -v muxsy-e2e-cache:/cache muxsy-e2e chown muxsy:muxsy /go /cache

unbundled: $(WEB_INSTALL_STAMP)
	cd web && bun run build --mode unbundled

e2e: web unbundled e2e-image
	@mkdir -p e2e/artifacts && chmod a+rwx e2e/artifacts
	$(GATE) $(E2E_RUN) -e MUXSY_E2E_MULTIPLEXERS=tmux muxsy-e2e sh e2e/run.sh suite $(ARGS)

# The same tests on this machine, which needs tmux and Node, and Docker for
# other hosts. One test per core would starve them all.
e2e-native: web test-web-plugins
	cd e2e && $(GATE) go test -count=1 -p 2 -parallel 4 $(or $(ARGS),./...)

# The multiplexer matrix: each backend's checks against its real multiplexer
# and e2e/multiplexers once per multiplexer. MULTIPLEXERS=zellij runs one.
MULTIPLEXERS ?= tmux,zellij,wezterm
e2e-multiplexers: e2e-image
	$(GATE) $(E2E_RUN) -e MUXSY_E2E_MULTIPLEXERS=$(MULTIPLEXERS) muxsy-e2e sh e2e/run.sh multiplexers

clean:
	rm -f muxsy
	find internal/webui/dist -mindepth 1 ! -name .gitkeep -delete

install: web
	go install -ldflags "$(LDFLAGS)" ./cmd/muxsy
