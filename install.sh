#!/bin/sh
# Installs or updates tentacles from the latest release.
# Usage: install.sh [<alias> <user@mac.local>]
set -eu

repo=GabiHert/tentacles
asset=tentacles-darwin-arm64
dir=${TENTACLES_DIR:-$HOME/.local/bin}

fail() { echo "tentacles: $*" >&2; exit 1; }

[ "$(uname -sm)" = "Darwin arm64" ] || fail "só funciona em Mac com Apple Silicon"
[ $# -eq 0 ] || [ $# -eq 2 ] || fail "uso: install.sh [<apelido> <usuario@mac.local>]"
command -v gh >/dev/null || fail "falta o gh: brew install gh && gh auth login"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
gh release download -R "$repo" -p "$asset" -p SHA256SUMS -D "$tmp" ||
	fail "não consegui baixar a release; confira o login com: gh auth status"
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
