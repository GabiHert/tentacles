# tentacles

Read README.md before changing anything. Everything in this repository is in English: code, messages, docs and commits.

- The daemon protects whoever lent the Mac. It must not depend on `internal/remote`, OrbStack or the network.
- Nothing in the code may assume a specific Mac, user or address.
- Rule changes start in `internal/policy`, with a test.
- `internal/prepare` runs as root on someone else's Mac: every step must be safe to repeat and must not damage what is already there.
- Run `go vet ./... && go test -race ./...` before finishing.
- Test the daemon with `--dry-run`. Without it, it kills the job user's session, Claude Code included.
- The MCP server does not offer `on`, `off`, `setup`, `deploy`, `add` or `clean`: only a person runs those.
- When a command is added or changed, also update `skill/SKILL.md` and the usage text in `main.go`.
