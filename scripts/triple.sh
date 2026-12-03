#!/usr/bin/env bash

platform=${1:?usage: cc.sh <platform>}

case "$platform" in
  linux_amd64)
    echo "x86_64-linux-musl"
    ;;
  linux_arm64)
    echo "aarch64-linux-musl"
    ;;
  *)
    echo "unknown platform: $platform" >&2
    exit 0
    ;;
esac