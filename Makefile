.PHONY: build test test-race e2etest web-deps web-dev web-build web-test web-typecheck all clean

export GOPROXY := https://goproxy.cn

VERSION := $(shell git describe --tags --always --dirty 2>/dev/null | sed 's/^v//' || echo dev)
# -s -w strips DWARF/symbols: ~32% smaller binary, ~1.5MB lower RSS,
# ~5ms faster startup. CGO_ENABLED=0 keeps the build fully static and
# portable (pure-Go DNS resolver, no glibc dependency at runtime).
LDFLAGS := -ldflags "-s -w -X main.version=$(VERSION)"
NPM_GLOBAL := $(shell npm root -g)

GO_PKGS := $(shell go list ./... 2>/dev/null | grep -v '/internal/e2e')

web-deps:
	@mkdir -p web/node_modules
	@for pkg in lit vite typescript vitest happy-dom; do \
		if [ ! -e web/node_modules/$$pkg ]; then ln -s $(NPM_GLOBAL)/$$pkg web/node_modules/$$pkg; fi; \
	done

web-dev: web-deps
	cd web && NODE_PATH=$(NPM_GLOBAL) vite

web-build: web-deps
	cd web && NODE_PATH=$(NPM_GLOBAL) vite build
	rm -rf internal/server/dist
	mkdir -p internal/server/dist
	cp -R web/dist/. internal/server/dist/
	touch internal/server/dist/.gitkeep

web-test: web-deps
	cd web && NODE_PATH=$(NPM_GLOBAL) vitest run

web-typecheck: web-deps
	cd web && NODE_PATH=$(NPM_GLOBAL) tsc --noEmit

# Unit tests only; E2E lives in internal/e2e with build tag e2e.
# Go unit tests do not depend on the web build; web has its own targets.
test:
	go test $(GO_PKGS)

test-race:
	go test -race $(GO_PKGS)

e2etest:
	go test -tags=e2e ./internal/e2e/

build: web-build
	mkdir -p dist
	CGO_ENABLED=0 go build $(LDFLAGS) -o dist/gatego-proxy ./cmd/gatego-proxy

all: web-build test web-typecheck web-test e2etest build

clean:
	rm -rf dist internal/server/dist web/dist
