#!/bin/sh
# Installs or updates tentacles from the latest release.
# Usage: install.sh [<alias> <user@mac.local>]
set -eu

url=https://github.com/GabiHert/tentacles/releases/latest/download
asset=tentacles-darwin-arm64
dir=${TENTACLES_DIR:-$HOME/.local/bin}

fail() { echo "tentacles: $*" >&2; exit 1; }

[ "$(uname -sm)" = "Darwin arm64" ] || fail "this needs a Mac with Apple Silicon"
[ $# -eq 0 ] || [ $# -eq 2 ] || fail "usage: install.sh [<alias> <user@mac.local>]"

tmp=$(mktemp -d)
trap 'rm -rf "${tmp:?}"' EXIT
for f in "$asset" SHA256SUMS; do
	curl -fsSL --proto '=https' -o "${tmp:?}/${f:?}" "$url/$f" || fail "could not download $f"
done
# The list also has the app's zip, which is not downloaded here.
(cd "${tmp:?}" && grep "  $asset\$" SHA256SUMS | shasum -a 256 -c >/dev/null) || fail "the checksum does not match"

mkdir -p "$dir"
chmod 755 "$tmp/$asset"
mv -f "${tmp:?}/${asset:?}" "${dir:?}/tentacles"
echo "installed: $dir/tentacles ($("$dir/tentacles" version))"

case ":$PATH:" in
*":$dir:"*) ;;
*)
	if [ -z "${TENTACLES_DIR:-}" ] && ! grep -qs '\.local/bin' "$HOME/.zshrc"; then
		printf '\nexport PATH="$HOME/.local/bin:$PATH"\n' >>"$HOME/.zshrc"
		echo "PATH set in ~/.zshrc"
	fi
	echo "open a new Terminal window to use the tentacles command"
	;;
esac

[ $# -eq 0 ] || "$dir/tentacles" add "$1" "$2"
