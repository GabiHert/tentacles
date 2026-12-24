#!/usr/bin/env bash
# Assembles Tentacles.app from the two built binaries. make build calls it.
# Usage: scripts/bundle.sh <command> <app-binary> <version> <app>
set -euo pipefail
cd "$(dirname "$0")/.."
# shellcheck source=/dev/null
source ./release.conf
usage="usage: scripts/bundle.sh <command> <app-binary> <version> <app>"
command_bin=${1:?$usage}
app_bin=${2:?$usage}
version=${3:?$usage}
app=${4:?$usage}
# The old bundle is replaced whole, so the path must be a bundle's.
case "$app" in *.app) ;; *) echo "bundle: $app is not an .app" >&2; exit 1 ;; esac
# The plist takes numbers only; a build off a tag keeps the tag's, and without one is 0.0.0.
version=${version#v}
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+ ]] && version=${BASH_REMATCH[0]} || version=0.0.0

rm -rf "${app:?}"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp build/darwin/icon.icns "${app:?}/Contents/Resources/icon.icns"
cp "${command_bin:?}" "${app:?}/Contents/MacOS/${COMMAND:?}"
cp "${app_bin:?}" "${app:?}/Contents/MacOS/${EXECUTABLE:?}"
sed "s/__VERSION__/$version/g" build/darwin/Info.plist >"${app:?}/Contents/Info.plist"
