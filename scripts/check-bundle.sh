#!/usr/bin/env bash
# Bundle check: the built Tentacles.app has its two executables, its icon, the right plist and a
# valid signature. The command must run and say its version.
set -uo pipefail
cd "$(dirname "$0")/.."
# shellcheck source=/dev/null
source ./release.conf
app="${1:-$APP_PATH}"
c="$app/Contents"

fail() {
  echo "check-bundle: FAIL $*"
  exit 1
}
plist() { plutil -extract "$1" raw "$c/Info.plist" 2>/dev/null; }
want() { [ "$(plist "$1")" = "$2" ] || fail "$1 is '$(plist "$1")', not '$2'"; }

[ -x "$c/MacOS/$EXECUTABLE" ] || fail "missing Contents/MacOS/$EXECUTABLE"
[ -x "$c/MacOS/$COMMAND" ] || fail "missing Contents/MacOS/$COMMAND"
[ -s "$c/Resources/icon.icns" ] || fail "missing the icon"
want CFBundleIdentifier "$BUNDLE_ID"
want CFBundleExecutable "$EXECUTABLE"
want CFBundleIconFile icon
want LSUIElement true
want LSMinimumSystemVersion 14.0
for bin in "$EXECUTABLE" "$COMMAND"; do
  otool -l "$c/MacOS/$bin" | grep -A4 LC_BUILD_VERSION | grep 'minos 14\.0' >/dev/null || fail "$bin does not run on macOS 14.0"
done
codesign --verify --deep --strict "$app" 2>/dev/null || fail "codesign --verify --deep --strict"
version="$("$c/MacOS/$COMMAND" version)" && [ -n "$version" ] ||
  fail "$COMMAND version printed nothing"

info="$(codesign -dv --verbose=2 "$app" 2>&1)"
if grep -qx 'Signature=adhoc' <<<"$info"; then
  signed="signed ad hoc"
elif grep -q '^Authority=Developer ID Application: ' <<<"$info"; then
  signed="signed with a Developer ID"
else
  fail "signed neither ad hoc nor with a Developer ID"
fi
echo "check-bundle: OK ($BUNDLE_ID $version, $signed)"
