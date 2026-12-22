.PHONY: dev test test-go test-e2e build-runtime assets setup clean \
        release snapshot package check test-node test-cache

ROOT := $(CURDIR)
export ROOT

GOOS_HOST   := $(shell go env GOOS)
GOARCH_HOST := $(shell go env GOARCH)
PLATFORM    := $(GOOS_HOST)_$(GOARCH_HOST)
MODE        ?= dev

DEV_OUT    ?= ./dist/wick$(if $(filter windows,$(GOOS_HOST)),.exe,)
E2E_BINARY ?= $(DEV_OUT)
PREFIX     := $(ROOT)/install/runtime-$(PLATFORM)

CLANG_CC  := $(ROOT)/toolchains/clang/linux_$(GOARCH_HOST)/bin/clang
CLANG_CXX := $(ROOT)/toolchains/clang/linux_$(GOARCH_HOST)/bin/clang++

# Lazily evaluated, so the scripts only run for targets that need them
CC_HOST  = $(shell $(ROOT)/scripts/cc.sh $(PLATFORM) $(CLANG_CC) $(CC))
CXX_HOST = $(shell $(ROOT)/scripts/cxx.sh $(PLATFORM) $(CLANG_CXX) $(CXX))

GO_TAGS        := byollvm llvm20
GO_BUILD_ENV    = CC=$(CC_HOST) CXX=$(CXX_HOST)
GO_EXTRA_COMPILE_FLAGS ?=

GO_LDFLAGS := -X main.version=dev -linkmode=external
ifeq ($(GOOS_HOST),linux)
GO_LDFLAGS += -extldflags=-static
endif

TEST_FLAGS ?=
TEST_PKGS  ?= ./...

GORELEASER_FLAGS ?=

RUNTIME_BUILD      := $(ROOT)/runtime/build
RUNTIME_BUILD_FILE := $(RUNTIME_BUILD)/build.ninja

E2E_DIR := $(ROOT)/dist/test
E2E_BIN := $(E2E_DIR)/e2e

CGO_ENV := dist/cgo-$(PLATFORM)-$(MODE).env

# Targets

dev: build-runtime assets $(CGO_ENV)
	$(GO_BUILD_ENV) \
	go build $(GO_EXTRA_COMPILE_FLAGS) \
		-tags "$(GO_TAGS)" \
		-ldflags "$(GO_LDFLAGS)" \
		-o "$(DEV_OUT)" ./src/cmd/wick

$(CGO_ENV): scripts/cgo-flags.sh
	@mkdir -p $(dir $@)
	./scripts/cgo-flags.sh $(MODE) $(PLATFORM) $@

-include $(CGO_ENV)
export CGO_ENABLED CGO_CFLAGS CGO_CXXFLAGS CGO_LDFLAGS

$(E2E_BIN): ./scripts/test/e2e.go
	@mkdir -p $(E2E_DIR)
	go build -o $(E2E_BIN) ./scripts/test/e2e.go

test-go: build-runtime assets $(CGO_ENV)
	$(GO_BUILD_ENV) \
	go test -tags "$(GO_TAGS)" $(TEST_FLAGS) $(TEST_PKGS)

test-e2e: dev $(E2E_BIN)
	$(E2E_BIN) --binary $(E2E_BINARY) --testDir tests/

test-node: ./editors/vscode/package.json
	@command -v node >/dev/null 2>&1 || { echo >&2 "Node.js is required but not installed. Aborting."; exit 1; }
	@command -v pnpm >/dev/null 2>&1 || { echo >&2 "pnpm is required but not installed. Aborting."; exit 1; }
	pnpm install --prefix editors/vscode
	pnpm --prefix editors/vscode run test

test-cache: dev
ifeq ($(GOOS_HOST),windows)
	@echo "skipping cache lock test on Windows"
else
	./scripts/test-cache-lock.sh "$(DEV_OUT)"
endif

test: test-go test-e2e test-node test-cache

assets:
	@mkdir -p $(dir $(DEV_OUT))
	go run ./scripts/prepare-assets.go

$(RUNTIME_BUILD_FILE): runtime/CMakeLists.txt
	cmake -S runtime -B $(RUNTIME_BUILD) -G Ninja \
		-DCMAKE_C_COMPILER=$(CC_HOST) \
		-DCMAKE_CXX_COMPILER=$(CXX_HOST) \
		-DCMAKE_C_COMPILER_LAUNCHER=sccache \
		-DCMAKE_CXX_COMPILER_LAUNCHER=sccache \
		-DCMAKE_BUILD_TYPE=Release \
		-DCMAKE_INSTALL_PREFIX="$(PREFIX)"

build-runtime: $(RUNTIME_BUILD_FILE)
	cmake --build $(RUNTIME_BUILD)
	cmake --install $(RUNTIME_BUILD)

setup:
	@command -v git-lfs >/dev/null 2>&1 || { echo >&2 "Git LFS is required but not installed. Aborting."; exit 1; }
	git config core.hooksPath .githooks
	git lfs pull
	git submodule update --remote "$(ROOT)/third_party/libclang"

clean:
	rm -rf "$(ROOT)/dist" "$(ROOT)/build" "$(RUNTIME_BUILD)"

release:
	goreleaser release --clean $(GORELEASER_FLAGS)

snapshot:
	goreleaser release --snapshot --clean $(GORELEASER_FLAGS)

package:
	goreleaser release --skip=publish --clean $(GORELEASER_FLAGS)

check:
	goreleaser check $(GORELEASER_FLAGS)
