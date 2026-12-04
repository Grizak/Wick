#!/usr/bin/env bash
# Prints the c compiler for one platform, e.g. "linux_amd64"
set -euo pipefail

platform=${1:?usage: cc.sh <platform> <linux_cc> <windows_cc>}

case "$platform" in
  linux_*)
    echo "$2"
    ;;
  windows_*)
    echo $(cygpath -m "$3")
    ;;
  darwin_*)
    echo "clang"
    ;;
  *)
    echo "unknown platform: $platform" >&2
    exit 1
    ;;
esac
