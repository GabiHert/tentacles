# description: OrbStack, to run containers (MEMORY_GB=4). Free for personal use only
# title: OrbStack

app=/Applications/OrbStack.app
config=$HOME/.orbstack/vmconfig.json

signed() {
	codesign --verify --deep --strict -R '=anchor apple generic and certificate leaf[subject.OU] = "HUAQ24HBR6"' "$1"
}

check() {
	[ -d "$app" ] || return 1
	"$app/Contents/MacOS/bin/orb" start >/dev/null 2>&1 || { echo 'OrbStack did not start' >&2; return 1; }
	"$app/Contents/MacOS/xbin/docker" run --rm hello-world >/dev/null
}

# The command that runs containers, for "run --image". Only says where it is.
containers() {
	[ -x "$app/Contents/MacOS/xbin/docker" ] && echo "$app/Contents/MacOS/xbin/docker"
}

# Only asks, and starts nothing. 0 is running, 2 starting and 1 stopped.
running() {
	[ -d "$app" ] || return 1
	"$app/Contents/MacOS/bin/orb" status >/dev/null 2>&1
	s=$?
	case $s in 0 | 2) return 0 ;; esac
	[ $s -le 128 ] && return 1
	return $s # killed: it could not tell
}

install() {
	if [ ! -d "$app" ]; then
		tmp=$(mktemp -d)
		echo "downloading, about 470 MB"
		curl -fsSL --proto '=https' -o "${tmp:?}/orb.dmg" https://orbstack.dev/download/stable/latest/arm64
		hdiutil attach -quiet -nobrowse -readonly -mountpoint "$tmp/mnt" "$tmp/orb.dmg"
		ok=0
		signed "$tmp/mnt/OrbStack.app" && ditto "${tmp:?}/mnt/OrbStack.app" "${app:?}.new" && mv "${app:?}.new" "${app:?}" && ok=1
		hdiutil detach -quiet -force "$tmp/mnt"
		rm -rf "${tmp:?}" "${app:?}.new"
		[ "$ok" = 1 ] || return 1
	fi
	if [ ! -e "$config" ]; then
		mkdir -p "$(dirname "$config")"
		data=
		# With disk-limit installed first, the containers share its limit.
		if [ -w /Volumes/Jobs ]; then
			mkdir -p /Volumes/Jobs/orbstack
			data='"data_dir": "/Volumes/Jobs/orbstack", '
		fi
		printf '{%s"memory_mib": %d, "docker.expose_ports_to_lan": false, "machines.expose_ports_to_lan": false, "setup.use_admin": false}\n' \
			"$data" $((${MEMORY_GB:-4} * 1024)) >"$config"
	fi
}
