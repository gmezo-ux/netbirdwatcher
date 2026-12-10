#!/usr/bin/env bash
# Build a universal (arm64 + x86_64) Birdwatcher.app and a compressed .dmg.
# Usage: scripts/package-macos.sh [version]
# Signing: set MACOS_SIGN_IDENTITY ("Developer ID Application: …") to sign with
# hardened runtime; otherwise the app is ad-hoc signed. Notarize afterwards with
# `xcrun notarytool submit dist/Birdwatcher-*.dmg --wait` when you have an Apple ID.
set -euo pipefail
cd "$(dirname "$0")/.."
VERSION="${1:-$(git describe --tags --always 2>/dev/null | sed 's/^v//' || echo dev)}"
OUT=dist
APP="$OUT/Birdwatcher.app"
LDFLAGS="-s -w -X main.version=$VERSION"
export MACOSX_DEPLOYMENT_TARGET=13.0

rm -rf "$APP" "$OUT"/Birdwatcher-*.dmg "$OUT"/Birdwatcher-*.pkg
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"

for arch in arm64 amd64; do
  CGO_ENABLED=1 GOOS=darwin GOARCH=$arch go build -trimpath -ldflags "$LDFLAGS" -o "$OUT/birdwatcher-darwin-$arch" ./cmd/birdwatcher
done
lipo -create -output "$APP/Contents/MacOS/birdwatcher" "$OUT/birdwatcher-darwin-arm64" "$OUT/birdwatcher-darwin-amd64"

sed "s/__VERSION__/$VERSION/g" packaging/macos/Info.plist > "$APP/Contents/Info.plist"
cp assets/Birdwatcher.icns "$APP/Contents/Resources/Birdwatcher.icns"

if [[ -n "${MACOS_SIGN_IDENTITY:-}" ]]; then
  codesign --force --options runtime --timestamp --sign "$MACOS_SIGN_IDENTITY" "$APP"
else
  codesign --force --sign - "$APP"
fi
codesign --verify --strict "$APP"

# DMG with an /Applications shortcut for drag-to-install.
STAGE="$(mktemp -d)"
cp -R "$APP" "$STAGE/"
ln -s /Applications "$STAGE/Applications"
hdiutil create -quiet -volname "Birdwatcher" -srcfolder "$STAGE" -fs HFS+ -format ULMO -ov "$OUT/Birdwatcher-$VERSION.dmg"
rm -rf "$STAGE"
[[ -n "${MACOS_SIGN_IDENTITY:-}" ]] && codesign --sign "$MACOS_SIGN_IDENTITY" --timestamp "$OUT/Birdwatcher-$VERSION.dmg"

# .pkg installer: installs to /Applications, links the CLI into /usr/local/bin, launches the app.
PKGROOT="$(mktemp -d)"
mkdir -p "$PKGROOT/Applications"
cp -R "$APP" "$PKGROOT/Applications/"
pkgbuild --quiet --root "$PKGROOT" --identifier app.birdwatcher.pkg --version "$VERSION" \
  --install-location / --scripts packaging/macos/scripts "$OUT/Birdwatcher-$VERSION.pkg.tmp"
rm -rf "$PKGROOT"
if [[ -n "${MACOS_INSTALLER_IDENTITY:-}" ]]; then
  productsign --sign "$MACOS_INSTALLER_IDENTITY" "$OUT/Birdwatcher-$VERSION.pkg.tmp" "$OUT/Birdwatcher-$VERSION.pkg"
  rm "$OUT/Birdwatcher-$VERSION.pkg.tmp"
else
  mv "$OUT/Birdwatcher-$VERSION.pkg.tmp" "$OUT/Birdwatcher-$VERSION.pkg"
fi

ls -lh "$OUT/Birdwatcher-$VERSION.dmg" "$OUT/Birdwatcher-$VERSION.pkg"
du -sh "$APP"
