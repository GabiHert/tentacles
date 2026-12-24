# description: Keeps project copies on a volume with a size limit (DISK_GB=20)

volume=/Volumes/Jobs
projects=$HOME/.tentacles/projects

check() {
	mount | grep -q " on $volume (apfs" && [ -w "$volume" ] && [ "$(readlink "$projects")" = "$volume/projects" ]
}

install() {
	if ! mount | grep -q " on $volume "; then
		gb=${DISK_GB:-20}
		free=$(($(df -k / | awk 'NR==2 {print $4}') / 1000000))
		[ "$free" -ge $((gb + 10)) ] || {
			echo "only $free GB free; $((gb + 10)) GB are needed, to leave 10 GB for the owner" >&2
			return 1
		}
		disk=$(diskutil info -plist / | plutil -extract APFSContainerReference raw -)
		sudo diskutil apfs addVolume "$disk" APFS Jobs -quota "${gb}g"
		sudo diskutil enableOwnership "$volume"
		sudo chown "$(id -u):staff" "$volume"
		chmod 700 "$volume"
	fi
	mkdir -p "$volume/projects" "$(dirname "$projects")"
	if [ -d "$projects" ] && [ ! -L "$projects" ]; then
		# Fails if a project is already there, rather than losing it.
		rmdir "$projects" || {
			echo "move or delete what is in $projects first (tentacles clean --projects)" >&2
			return 1
		}
	fi
	ln -sfn "$volume/projects" "$projects"
}
