#!/usr/bin/env bash
# Builds "Tentacles Demo.app": the real app with fake Macs and a temporary home, as an app of its
# own, so that it never shares notifications or settings with an installed Tentacles. It is for
# trying the app and is never released. make demo calls it, after the frontend is built.
set -euo pipefail
cd "$(dirname "$0")/.."
# shellcheck source=/dev/null
source ./release.conf
version=v0.5.0 # newer than one of the fake Macs, to show an update
app="build/bin/Tentacles Demo.app"
parts=build/bin/demo-parts
flags="-s -w -X main.version=$version"

export GOARCH=arm64 CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=14.0 CGO_CFLAGS=-mmacosx-version-min=14.0
export CGO_LDFLAGS=-mmacosx-version-min=14.0
go build -trimpath -ldflags "$flags" -o "$parts/tentacles" .
CGO_LDFLAGS="-framework UniformTypeIdentifiers $CGO_LDFLAGS" \
  go build -tags "desktop,production,demo${DEMO_TAGS:+,$DEMO_TAGS}" -trimpath -ldflags "$flags" -o "$parts/app" ./app
bash scripts/bundle.sh "$parts/tentacles" "$parts/app" "$version" "$app"
plutil -replace CFBundleIdentifier -string "$BUNDLE_ID.demo" "$app/Contents/Info.plist"
plutil -replace CFBundleName -string "Tentacles Demo" "$app/Contents/Info.plist"
plutil -replace CFBundleDisplayName -string "Tentacles Demo" "$app/Contents/Info.plist"
bash scripts/sign-bundle.sh "$app"
codesign --verify --deep --strict "$app"
echo "demo: $app"
