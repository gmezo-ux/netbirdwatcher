#!/usr/bin/env bash
# Build Linux binaries + .tar.gz, .deb, .rpm (needs nfpm) and AppImage (needs appimagetool).
# Usage: scripts/package-linux.sh [version]
set -euo pipefail
cd "$(dirname "$0")/.."
VERSION="${1:-$(git describe --tags --always 2>/dev/null | sed 's/^v//' || echo dev)}"
mkdir -p dist
for ARCH in amd64 arm64; do
  CGO_ENABLED=0 GOOS=linux GOARCH=$ARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o dist/netbirdwatcher-linux-$ARCH ./cmd/netbirdwatcher
  STAGE="$(mktemp -d)"
  cp dist/netbirdwatcher-linux-$ARCH "$STAGE/netbirdwatcher"
  cp packaging/linux/netbirdwatcher.desktop README.md LICENSE THIRD_PARTY_NOTICES.md "$STAGE/"
  tar -C "$STAGE" -czf dist/netbirdwatcher-$VERSION-linux-$ARCH.tar.gz netbirdwatcher netbirdwatcher.desktop README.md LICENSE THIRD_PARTY_NOTICES.md
  rm -rf "$STAGE"
  if command -v nfpm >/dev/null; then
    for fmt in deb rpm; do
      # nfpm does not expand env vars in file paths, so render a per-arch config.
      sed -e "s/\${ARCH}/$ARCH/g" -e "s/\${VERSION}/$VERSION/g" packaging/linux/nfpm.yaml > dist/nfpm-$ARCH.yaml
      nfpm package -f dist/nfpm-$ARCH.yaml -p $fmt -t dist/
    done
  fi
done

if command -v appimagetool >/dev/null; then
  for ARCH in amd64 arm64; do
    AARCH=$([[ $ARCH == amd64 ]] && echo x86_64 || echo aarch64)
    APPDIR="$(mktemp -d)/NetbirdWatcher.AppDir"
    mkdir -p "$APPDIR/usr/bin"
    cp dist/netbirdwatcher-linux-$ARCH "$APPDIR/usr/bin/netbirdwatcher"
    cp packaging/linux/netbirdwatcher.desktop "$APPDIR/"
    cp internal/icons/color-64.png "$APPDIR/netbirdwatcher.png"
    mkdir -p "$APPDIR/usr/share/doc/netbirdwatcher" && cp LICENSE THIRD_PARTY_NOTICES.md "$APPDIR/usr/share/doc/netbirdwatcher/"
    printf '#!/bin/sh\nexec "$(dirname "$(readlink -f "$0")")/usr/bin/netbirdwatcher" "$@"\n' > "$APPDIR/AppRun"
    chmod +x "$APPDIR/AppRun"
    ARCH=$AARCH appimagetool --no-appstream "$APPDIR" dist/NetbirdWatcher-$VERSION-$AARCH.AppImage
  done
fi
ls -lh dist/ | grep -E 'linux|deb|rpm|AppImage'
