# tentacles

Read README.md before changing anything. Everything in this repository is in English: code, messages, docs and commits.

- The core only connects over SSH, protects the owner and runs jobs. It installs no software: that is what `internal/extensions` is for.
- The core names no container product. It talks to a docker-compatible command that an installed extension prints from `containers()`.
- The daemon protects whoever lent the Mac. It must not depend on `internal/remote`, extensions, the job queue or the network.
- The job dispatcher asks the daemon before every start and resume, and runs from the installed command, whose path the daemon spares.
- Nothing in the code may assume a specific Mac, user or address.
- Rule changes start in `internal/policy`, with a test.
- `internal/prepare` runs as root on someone else's Mac, and extensions may use `sudo` there: every step must be safe to repeat and must not damage what is already there.
- Run `go vet ./... && go test -race ./...` before finishing.
- Test the daemon with `--dry-run`. Without it, it kills the job user's session, Claude Code included.
- The MCP server does not offer `on`, `off`, `setup`, `extend`, `deploy`, `add` or `clean`: only a person runs those.
- When a command is added or changed, also update `skill/SKILL.md` and the usage text in `main.go`.
