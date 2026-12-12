.PHONY: release snapshot build clean check package dev test-go assets build-runtime setup test test-e2e

ROOT := $(CURDIR)
export ROOT
GOOS_HOST := $(shell go env GOOS)
GOARCH_HOST := $(shell go env GOARCH)
DEV_OUT ?= ./dist/wick$(if $(filter windows,$(GOOS_HOST)),.exe,)
TRIPLE_HOST := $(shell $(ROOT)/scripts/triple.sh $(GOOS_HOST)_$(GOARCH_HOST))
LLVM_INCLUDE := $(ROOT)/src/internal/llvm/toolchain/include/$(GOOS_HOST)_$(GOARCH_HOST)
CLANG_TOOLCHAIN := $(ROOT)/toolchains/clang/linux_$(GOARCH_HOST)
CLANG_CC := $(CLANG_TOOLCHAIN)/bin/clang
CLANG_CXX := $(CLANG_TOOLCHAIN)/bin/clang++
PREFIX := $(ROOT)/install/runtime-$(GOOS_HOST)-$(GOARCH_HOST)

GO_EXTRA_COMPILE_FLAGS ?=

# Lazily evaluated, so the script only runs for targets that need it
LDFLAGS_HOST = $(shell $(ROOT)/scripts/llvm-ldflags.sh $(GOOS_HOST)_$(GOARCH_HOST))
CC_HOST = $(shell $(ROOT)/scripts/cc.sh $(GOOS_HOST)_$(GOARCH_HOST) $(CLANG_CC) $(CC))
CXX_HOST = $(shell $(ROOT)/scripts/cxx.sh $(GOOS_HOST)_$(GOARCH_HOST) $(CLANG_CXX) $(CXX))

ifeq ($(GOOS_HOST),linux)
GO_LDFLAGS := -X main.version=dev -linkmode=external -extldflags=-static
CGO_EXTRA_CFLAGS :=
CGO_EXTRA_CXXFLAGS :=
else ifeq ($(GOOS_HOST),windows)
GO_LDFLAGS := -X main.version=dev -linkmode=external
CGO_EXTRA_CFLAGS := -DCINDEX_NO_EXPORTS
CGO_EXTRA_CXXFLAGS := -DCINDEX_NO_EXPORTS
else
GO_LDFLAGS := -X main.version=dev -linkmode=external
CGO_EXTRA_CFLAGS :=
CGO_EXTRA_CXXFLAGS :=
endif

dev: build-runtime assets
	CC=$(CC_HOST) \
	CXX=$(CXX_HOST) \
	CGO_ENABLED=1 \
	CGO_CFLAGS="-I$(LLVM_INCLUDE) -ffunction-sections -fdata-sections -flto $(CGO_EXTRA_CFLAGS)" \
	CGO_CXXFLAGS="-I$(LLVM_INCLUDE) -std=c++17 -ffunction-sections -fdata-sections -flto $(CGO_EXTRA_CXXFLAGS)" \
	CGO_LDFLAGS="$(LDFLAGS_HOST)" \
	go build $(GO_EXTRA_COMPILE_FLAGS) -tags "byollvm llvm20" \
	-ldflags "$(GO_LDFLAGS)" \
	-o "$(DEV_OUT)" ./src/cmd/wick

TEST_FLAGS ?= -v ./src/...

test-go: build-runtime assets
	CC=gcc \
	CXX=g++ \
	CGO_ENABLED=1 \
	CGO_CFLAGS="-I$(LLVM_INCLUDE) -ffunction-sections -fdata-sections -flto" \
	CGO_CXXFLAGS="-I$(LLVM_INCLUDE) -std=c++17 -ffunction-sections -fdata-sections -flto" \
	CGO_LDFLAGS="$(LDFLAGS_HOST)" \
	go test -tags "byollvm llvm20" \
	 $(TEST_FLAGS)

GORELEASER_FLAGS ?=

release:
	goreleaser release --clean $(GORELEASER_FLAGS)

snapshot:
	goreleaser release --snapshot --clean $(GORELEASER_FLAGS)

check:
	goreleaser check $(GORELEASER_FLAGS)

clean:
	@test -n "$$ROOT" || { echo "ROOT is not set"; exit 1; }
	rm -rf "$$ROOT/dist" "$$ROOT/build" "$$ROOT/runtime/build"

package:
	goreleaser release --skip=publish --clean $(GORELEASER_FLAGS)

setup:
	git config core.hooksPath .githooks

assets:
	@mkdir -p $(dir $(DEV_OUT))
	go run ./scripts/prepare-assets.go

RUNTIME_BUILD := $(ROOT)/runtime/build
RUNTIME_BUILD_FILE := $(RUNTIME_BUILD)/build.ninja

$(RUNTIME_BUILD_FILE): runtime/CMakeLists.txt
	cmake -S runtime -B $(RUNTIME_BUILD) -G Ninja \
		-DCMAKE_C_COMPILER=$(CC_HOST) \
		-DCMAKE_CXX_COMPILER=$(CXX_HOST) \
		-DCMAKE_C_COMPILER_LAUNCHER=sccache \
		-DCMAKE_CXX_COMPILER_LAUNCHER=sccache \
		-DCMAKE_BUILD_TYPE=Release \
		-DCMAKE_INSTALL_PREFIX="$(PREFIX)" \

build-runtime: $(RUNTIME_BUILD_FILE)
	cmake --build $(RUNTIME_BUILD)
	cmake --install $(RUNTIME_BUILD)

E2E_BINARY ?= $(DEV_OUT)

test-e2e: dev
	go build -o $(ROOT)/dist/test/e2e ./scripts/test/e2e.go
	./dist/test/e2e --binary $(E2E_BINARY) --testDir tests/

test: test-go test-e2e
	@echo Success!
