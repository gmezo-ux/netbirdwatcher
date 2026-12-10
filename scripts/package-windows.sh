#!/usr/bin/env bash
# Cross-compile Windows builds (icon + manifest embedded via go-winres) and zip them.
# Usage: scripts/package-windows.sh [version]
set -euo pipefail
cd "$(dirname "$0")/.."
VERSION="${1:-$(git describe --tags --always 2>/dev/null | sed 's/^v//' || echo dev)}"
NUMVER="$(echo "$VERSION" | grep -Eo '^[0-9]+(\.[0-9]+){0,2}' || echo 0.0.0).0"
mkdir -p dist
go run github.com/tc-hib/go-winres@v0.3.3 make --in packaging/windows/winres.json \
  --out cmd/netbirdwatcher/rsrc --arch amd64,arm64 --file-version "$NUMVER" --product-version "$NUMVER"
trap 'rm -f cmd/netbirdwatcher/rsrc_windows_*.syso' EXIT
for ARCH in amd64 arm64; do
  GOOS=windows GOARCH=$ARCH go build -trimpath -ldflags "-s -w -H windowsgui -X main.version=$VERSION" -o dist/netbirdwatcher-windows-$ARCH.exe ./cmd/netbirdwatcher
  STAGE="$(mktemp -d)"
  cp dist/netbirdwatcher-windows-$ARCH.exe "$STAGE/netbirdwatcher.exe"
  cp README.md "$STAGE/README.txt"
  cp LICENSE "$STAGE/LICENSE.txt"
  cp THIRD_PARTY_NOTICES.md "$STAGE/THIRD_PARTY_NOTICES.txt"
  (cd "$STAGE" && zip -q -9 "$OLDPWD/dist/NetbirdWatcher-$VERSION-windows-$ARCH.zip" netbirdwatcher.exe README.txt LICENSE.txt THIRD_PARTY_NOTICES.txt)
  rm -rf "$STAGE"
done
ls -lh dist/ | grep windows
