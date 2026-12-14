#!/bin/sh
# Build the Magisk/KernelSU module package without touching the working tree:
# everything is assembled in dist/stage with the requested version written into
# a copy of module.prop. GoReleaser refuses to run on a dirty tree, so the
# source files must stay unmodified.
set -e
cd "$(dirname "$0")"

VER=${1:-$(sed -n 's/^version=//p' module/module.prop)}
CODE=${2:-$(sed -n 's/^versionCode=//p' module/module.prop)}
[ -n "$VER" ] || { echo "no version given and module.prop has none" >&2; exit 1; }

STAGE=build/stage
OUT=build/pdctl-magisk-ksu-$VER.zip
rm -rf "$STAGE" "$OUT"
mkdir -p "$STAGE/bin" "$STAGE/system/bin"

cp -a module/service.sh module/ctl.sh module/lib.sh module/action.sh \
      module/diagnose.sh module/uninstall.sh "$STAGE"/
sed "s|^version=.*|version=$VER|; s|^versionCode=.*|versionCode=$CODE|" \
    module/module.prop > "$STAGE/module.prop"

CGO_ENABLED=0 GOOS=linux GOARCH=arm64 \
  go build -trimpath -ldflags "-s -w -X main.version=$VER" -o "$STAGE/bin/pdctl" .
cp "$STAGE/bin/pdctl" "$STAGE/system/bin/pdctl"
chmod 755 "$STAGE/bin/pdctl" "$STAGE/system/bin/pdctl" "$STAGE"/*.sh

(cd "$STAGE" && zip -qr "../pdctl-magisk-ksu-$VER.zip" .)
echo "$OUT  (versionCode $CODE, binary $("$STAGE/bin/pdctl" version))"
