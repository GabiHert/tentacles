#!/bin/sh
# Installs or updates tentacles from the latest release.
# Usage: install.sh [<alias> <user@mac.local>]
set -eu

url=https://github.com/GabiHert/tentacles/releases/latest/download
asset=tentacles-darwin-arm64
dir=${TENTACLES_DIR:-$HOME/.local/bin}

fail() { echo "tentacles: $*" >&2; exit 1; }

[ "$(uname -sm)" = "Darwin arm64" ] || fail "só funciona em Mac com Apple Silicon"
[ $# -eq 0 ] || [ $# -eq 2 ] || fail "uso: install.sh [<apelido> <usuario@mac.local>]"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
for f in "$asset" SHA256SUMS; do
	curl -fsSL --proto '=https' -o "$tmp/$f" "$url/$f" || fail "não consegui baixar $f"
done
(cd "$tmp" && shasum -a 256 -c SHA256SUMS >/dev/null) || fail "o checksum não confere"

mkdir -p "$dir"
chmod 755 "$tmp/$asset"
mv -f "$tmp/$asset" "$dir/tentacles"
echo "instalado: $dir/tentacles ($("$dir/tentacles" version))"

case ":$PATH:" in
*":$dir:"*) ;;
*)
	if [ -z "${TENTACLES_DIR:-}" ] && ! grep -qs '\.local/bin' "$HOME/.zshrc"; then
		printf '\nexport PATH="$HOME/.local/bin:$PATH"\n' >>"$HOME/.zshrc"
		echo "PATH ajustado em ~/.zshrc"
	fi
	echo "abra outra janela do Terminal para usar o comando tentacles"
	;;
esac

[ $# -eq 0 ] || "$dir/tentacles" add "$1" "$2"
