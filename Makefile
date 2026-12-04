.PHONY: release snapshot build clean check package dev test-go assets build-runtime setup test test-e2e

ROOT := $(CURDIR)
GOOS_HOST := $(shell go env GOOS)
GOARCH_HOST := $(shell go env GOARCH)
DEV_OUT ?= ./dist/wick$(if $(filter windows,$(GOOS_HOST)),.exe,)
TRIPLE_HOST := $(shell $(ROOT)/scripts/triple.sh $(GOOS_HOST)_$(GOARCH_HOST))
LLVM_INCLUDE := $(ROOT)/src/internal/llvm/toolchain/include/$(GOOS_HOST)_$(GOARCH_HOST)
MUSL_TOOLCHAIN := $(ROOT)/toolchains/musl/linux_$(GOARCH_HOST)
MUSL_CC := $(MUSL_TOOLCHAIN)/bin/$(TRIPLE_HOST)-gcc
MUSL_CXX := $(MUSL_TOOLCHAIN)/bin/$(TRIPLE_HOST)-g++
PREFIX := $(ROOT)/install/runtime-$(GOOS_HOST)-$(GOARCH_HOST)

# Lazily evaluated, so the script only runs for targets that need it
LDFLAGS_HOST = $(shell $(ROOT)/scripts/llvm-ldflags.sh $(GOOS_HOST)_$(GOARCH_HOST))
CC_HOST = $(shell $(ROOT)/scripts/cc.sh $(GOOS_HOST)_$(GOARCH_HOST) $(MUSL_CC) $(CC))
CXX_HOST = $(shell $(ROOT)/scripts/cxx.sh $(GOOS_HOST)_$(GOARCH_HOST) $(MUSL_CXX) $(CXX))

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
	go build -tags "byollvm llvm20" \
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
	rm -rf dist build runtime/build

package:
	goreleaser release --skip=publish --clean $(GORELEASER_FLAGS)

setup:
	git config core.hooksPath .githooks

assets:
	@mkdir -p $(dir $(DEV_OUT))
	go run ./scripts/prepare-assets.go

RUNTIME_BUILD := runtime/build
RUNTIME_BUILD_FILE := $(RUNTIME_BUILD)/build.ninja

$(RUNTIME_BUILD_FILE): runtime/CMakeLists.txt
	cmake -S runtime -B $(RUNTIME_BUILD) -G Ninja \
		-DCMAKE_C_COMPILER=$(CC_HOST) \
		-DCMAKE_CXX_COMPILER=$(CXX_HOST) \
		-DCMAKE_C_COMPILER_LAUNCHER=sccache \
		-DCMAKE_CXX_COMPILER_LAUNCHER=sccache \
		-DCMAKE_BUILD_TYPE=Release \
		-DCMAKE_INSTALL_PREFIX="$(PREFIX)" \
		-DCMAKE_EXPORT_COMPILE_COMMANDS=ON

build-runtime: $(RUNTIME_BUILD_FILE)
	grep -E 'CMAKE_C_COMPILER(:FILEPATH|:STRING)?=|CMAKE_C_COMPILER_TARGET|CMAKE_C_FLAGS' $(RUNTIME_BUILD)/CMakeCache.txt
  cmake --build $(RUNTIME_BUILD) --verbose	
	cmake --install $(RUNTIME_BUILD)

E2E_BINARY ?= $(DEV_OUT)

test-e2e: dev
	go run ./scripts/test/e2e.go --binary $(E2E_BINARY) --testDir tests/

test: test-go test-e2e
	@echo Success!
