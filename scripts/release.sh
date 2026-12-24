#!/bin/sh
# Tests, builds and publishes a release. Usage: scripts/release.sh v0.1.0
set -eu
cd "$(dirname "$0")/.."

version=${1:?uso: scripts/release.sh v0.1.0}
asset=tentacles-darwin-arm64

[ "$(git branch --show-current)" = main ] || { echo "publique a partir da main" >&2; exit 1; }
[ -z "$(git status --porcelain)" ] || { echo "há mudanças sem commit" >&2; exit 1; }
git fetch -q origin main
[ "$(git rev-parse HEAD)" = "$(git rev-parse origin/main)" ] || { echo "a main está diferente do GitHub" >&2; exit 1; }

go vet ./...
go test -race ./...
rm -rf dist && mkdir dist
GOARCH=arm64 CGO_ENABLED=1 go build -trimpath -ldflags "-s -w -X main.version=$version" -o "dist/$asset" .
(cd dist && shasum -a 256 "$asset" >SHA256SUMS)
gh release create "$version" "dist/$asset" dist/SHA256SUMS --target "$(git rev-parse HEAD)" --title "$version" --generate-notes
