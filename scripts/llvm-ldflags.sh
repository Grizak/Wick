#!/usr/bin/env bash
# Prints CGO_LDFLAGS for one platform, e.g. "linux_amd64", from the copied LLVM archives.
set -euo pipefail

platform=${1:?usage: llvm-ldflags.sh <platform>}
root=$(cd "$(dirname "$0")/.." && pwd)
dir="$root/src/internal/llvm/toolchain/lib/$platform"

clang_tc="$root/toolchains/clang/$platform/lib/clang/20/lib/linux"

if [ ! -d "$dir" ]; then
  echo "no LLVM libraries in $dir" >&2
  exit 1
fi

# On Windows (MSYS2), emit a mixed path like D:/a/Wick/Wick/... that native
# MinGW ld and gcc can open. /d/... paths only work inside MSYS2 itself.
if command -v cygpath >/dev/null 2>&1; then
  dir=$(cygpath -m "$dir")
fi

libs=()
for f in "$dir"/lib*.a; do
  base=$(basename "$f" .a)
  libs+=("-l${base#lib}")
done

if [ "${#libs[@]}" -eq 0 ]; then
  echo "no lib*.a archives in $dir" >&2
  exit 1
fi

case "$platform" in
  linux_*)
    # The g++ driver adds -lstdc++ itself, so it's not listed here.
    echo "-Wl,--error-limit=0 -L$dir -Wl,--start-group ${libs[*]} -Wl,--end-group $clang_tc/libc++.a $clang_tc/libc++abi.a $clang_tc/libunwind.a $clang_tc/libcxa_thread_atexit_impl.a -lm -ldl -pthread -flto -Wl,--gc-sections"
    ;;
  windows_amd64)
    echo "-L$dir -Wl,--start-group ${libs[*]} -Wl,--end-group -static-libgcc -static-libstdc++ -lwinpthread -lpsapi -lshell32 -lole32 -luuid -ladvapi32 -lntdll -lws2_32 -flto -fuse-ld=lld -lversion -Wl,--gc-sections"
    ;;
  windows_arm64)
    echo "-L$dir -Wl,--start-group ${libs[*]} -Wl,--end-group -static -static-libgcc -static-libstdc++ -lwinpthread -lpsapi -lshell32 -lole32 -luuid -ladvapi32 -lntdll -lws2_32 -flto -lversion -Wl,--gc-sections"
    ;;
  darwin_*)
    # ld64 has no --start-group. Order matters, so if you see undefined
    # symbols, add -Wl,-all_load here.
    echo "-L$dir ${libs[*]} -lc++ -lm -lxml2"
    ;;
  *)
    echo "unknown platform: $platform" >&2
    exit 1
    ;;
esac
