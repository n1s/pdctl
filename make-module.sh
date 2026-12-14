#!/bin/sh
# Build the Magisk/KernelSU module package: stamp the binary with
# module.prop's version so the module version and `pdctl version` can never
# drift apart.
set -e
cd "$(dirname "$0")"

# Optional first argument overrides the version (used by CI from the git tag).
VER=${1:-$(sed -n 's/^version=//p' module/module.prop)}
CODE=$(sed -n 's/^versionCode=//p' module/module.prop)
[ -n "$VER" ] || { echo "module.prop has no version" >&2; exit 1; }

mkdir -p module/bin module/system/bin
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 \
  go build -trimpath -ldflags "-s -w -X main.version=$VER" -o module/bin/pdctl .
cp module/bin/pdctl module/system/bin/pdctl
chmod 755 module/bin/pdctl module/system/bin/pdctl module/*.sh

OUT=dist/pdctl-magisk-ksu-$VER.zip
mkdir -p dist
rm -f "$OUT"
(cd module && zip -qr "../$OUT" .)
echo "$OUT  (versionCode $CODE, binary $("$PWD/module/bin/pdctl" version 2>/dev/null || echo '?'))"
