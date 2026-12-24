#!/bin/sh
# Renders assets/app-icon.svg into build/darwin/icon.icns, which is committed so
# that a build needs no converter. Run it after changing the drawing.
set -eu
cd "$(dirname "$0")/.."
chrome=${CHROME:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}
tmp=$(mktemp -d)
trap 'rm -rf "${tmp:?}"' EXIT
# A throwaway profile with a mock keychain: nothing of the person's is read.
"$chrome" --headless=new --disable-gpu --no-first-run --use-mock-keychain --password-store=basic \
	--user-data-dir="${tmp:?}/profile" --force-device-scale-factor=1 --window-size=1024,1024 \
	--default-background-color=00000000 --screenshot="${tmp:?}/icon.png" \
	"file://$PWD/assets/app-icon.svg" >/dev/null 2>&1
set="$tmp/icon.iconset"
mkdir "$set"
for size in 16 32 128 256 512; do
	sips -z $size $size "$tmp/icon.png" --out "$set/icon_${size}x$size.png" >/dev/null
	sips -z $((size * 2)) $((size * 2)) "$tmp/icon.png" --out "$set/icon_${size}x$size@2x.png" >/dev/null
done
iconutil -c icns "$set" -o build/darwin/icon.icns
echo "icon: build/darwin/icon.icns"
