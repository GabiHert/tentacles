#!/usr/bin/env bash
# Builds a release into build/release: the app's zip, the command on its own (for install.sh and
# borrowed Macs) and a checksum list for each. It does not publish; scripts/release.sh does.
# Usage: scripts/build-release.sh v1.2.3
#
# Signing, from the environment:
#   SIGN_IDENTITY   "Developer ID Application: Name (TEAMID)". Unset: ad hoc.
#   NOTARY_KEY_PATH, NOTARY_KEY_ID, NOTARY_ISSUER
#                   An App Store Connect API key (.p8) for notarytool. With these and a Developer
#                   ID, the app is notarized and the ticket stapled.
# From the release-updater skill (~/.claude/skills/release-updater).
set -euo pipefail
cd "$(dirname "$0")/.."
# shellcheck source=/dev/null
source ./release.conf
tag="${1:?usage: scripts/build-release.sh vX.Y.Z}"
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] || { echo "build-release: '$tag' is not a vX.Y.Z tag" >&2; exit 1; }
VERSION="$tag"
version="${tag#v}"
OUT=build/release
zip_name="$APP_NAME-$tag-darwin-$ARCH.zip"
command_name="$COMMAND-darwin-$ARCH"

log() { echo "build-release: $*"; }
die() { echo "build-release: $*" >&2; exit 1; }

rm -rf "${OUT:?}"
mkdir -p "$OUT"

log "building $tag"
VERSION="$VERSION" eval "$BUILD_CMD"

# The bundle's version is the tag, so Finder and macOS show the release. Sign again after it.
plutil -replace CFBundleShortVersionString -string "$version" "$APP_PATH/Contents/Info.plist"
plutil -replace CFBundleVersion -string "$version" "$APP_PATH/Contents/Info.plist"
bash scripts/sign-bundle.sh "$APP_PATH"
bash scripts/check-bundle.sh "$APP_PATH" || die "the bundle failed its check"

# ditto keeps symlinks, permissions and the signature; --keepParent puts <App>.app at the top of
# the zip, which is where the updater looks.
ditto -c -k --keepParent "${APP_PATH:?}" "${OUT:?}/${zip_name:?}"

ident="${SIGN_IDENTITY:-}"
if [ -n "$ident" ] && [ -n "${NOTARY_KEY_PATH:-}" ]; then
  log "notarizing (this takes a few minutes)"
  xcrun notarytool submit "$OUT/$zip_name" --key "$NOTARY_KEY_PATH" --key-id "$NOTARY_KEY_ID" \
    --issuer "$NOTARY_ISSUER" --wait --timeout 30m
  xcrun stapler staple "$APP_PATH"
  xcrun stapler validate "$APP_PATH"
  # Zip again so the download carries the stapled ticket and opens offline.
  rm -f "${OUT:?}/${zip_name:?}"
  ditto -c -k --keepParent "${APP_PATH:?}" "${OUT:?}/${zip_name:?}"
elif [ -n "$ident" ]; then
  log "NOTARY_KEY_PATH is not set: signed with a Developer ID but not notarized; Gatekeeper will refuse it"
fi

cp "${APP_PATH:?}/Contents/MacOS/${COMMAND:?}" "${OUT:?}/${command_name:?}"
codesign --verify --strict "$OUT/$command_name" || die "the command's signature does not hold outside the app"
# Two lists: every installer of the command checks the whole of SHA256SUMS, so it must not name the
# zip. The app's updater reads the other.
(cd "${OUT:?}" && shasum -a 256 "$command_name" >SHA256SUMS && shasum -a 256 "$zip_name" >"$APP_NAME-SHA256SUMS")
log "done:"
ls -l "$OUT"
cat "$OUT/SHA256SUMS"
