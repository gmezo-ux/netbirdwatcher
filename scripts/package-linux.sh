#!/usr/bin/env bash
# Build Linux binaries + .tar.gz, .deb, .rpm (needs nfpm) and AppImage (needs appimagetool).
# Usage: scripts/package-linux.sh [version]
set -euo pipefail
cd "$(dirname "$0")/.."
VERSION="${1:-$(git describe --tags --always 2>/dev/null | sed 's/^v//' || echo dev)}"
mkdir -p dist
for ARCH in amd64 arm64; do
  CGO_ENABLED=0 GOOS=linux GOARCH=$ARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o dist/birdwatcher-linux-$ARCH ./cmd/birdwatcher
  STAGE="$(mktemp -d)"
  cp dist/birdwatcher-linux-$ARCH "$STAGE/birdwatcher"
  cp packaging/linux/birdwatcher.desktop README.md "$STAGE/"
  tar -C "$STAGE" -czf dist/birdwatcher-$VERSION-linux-$ARCH.tar.gz birdwatcher birdwatcher.desktop README.md
  rm -rf "$STAGE"
  if command -v nfpm >/dev/null; then
    for fmt in deb rpm; do
      VERSION=$VERSION ARCH=$ARCH nfpm package -f packaging/linux/nfpm.yaml -p $fmt -t dist/
    done
  fi
done

if command -v appimagetool >/dev/null; then
  for ARCH in amd64 arm64; do
    AARCH=$([[ $ARCH == amd64 ]] && echo x86_64 || echo aarch64)
    APPDIR="$(mktemp -d)/Birdwatcher.AppDir"
    mkdir -p "$APPDIR/usr/bin"
    cp dist/birdwatcher-linux-$ARCH "$APPDIR/usr/bin/birdwatcher"
    cp packaging/linux/birdwatcher.desktop "$APPDIR/"
    cp internal/icons/color-64.png "$APPDIR/birdwatcher.png"
    printf '#!/bin/sh\nexec "$(dirname "$(readlink -f "$0")")/usr/bin/birdwatcher" "$@"\n' > "$APPDIR/AppRun"
    chmod +x "$APPDIR/AppRun"
    ARCH=$AARCH appimagetool --no-appstream "$APPDIR" dist/Birdwatcher-$VERSION-$AARCH.AppImage
  done
fi
ls -lh dist/ | grep -E 'linux|deb|rpm|AppImage'
