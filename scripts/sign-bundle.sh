#!/usr/bin/env bash
# Signs Tentacles.app inside-out: the command, then the bundle. Ad hoc, unless SIGN_IDENTITY names
# a Developer ID, which also gets the hardened runtime and a timestamp for notarization.
set -euo pipefail
cd "$(dirname "$0")/.."
# shellcheck source=/dev/null
source ./release.conf
app="${1:-$APP_PATH}"
ident="${SIGN_IDENTITY:--}"
opts=()
if [ "$ident" = "-" ]; then
  echo "sign-bundle: signing ad hoc"
else
  opts=(--options runtime --timestamp)
  echo "sign-bundle: signing with $ident (hardened runtime)"
fi
codesign -f -s "$ident" ${opts[@]+"${opts[@]}"} --identifier "$BUNDLE_ID.cli" "$app/Contents/MacOS/$COMMAND"
codesign -f -s "$ident" ${opts[@]+"${opts[@]}"} "$app"
