# description: Claude Code, for "tentacles claude" (then run: tentacles claude-login)

check() {
	command -v claude >/dev/null
}

install() {
	curl -fsSL https://claude.ai/install.sh | bash
}
