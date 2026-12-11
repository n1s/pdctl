#!/bin/sh
# Cross-compile a static aarch64 binary that runs on Android under `su`.
set -e
cd "$(dirname "$0")"
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 \
  go build -trimpath -ldflags "-s -w" -o pdctl .
ls -l pdctl
