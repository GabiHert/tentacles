# tentacles

Read README.md before changing anything. Everything in this repository is in English: code, messages, docs and commits.

- The core only connects over SSH, protects the owner and runs jobs. It installs no software: that is what `internal/extensions` is for.
- The core names no container product. It talks to a docker-compatible command that an installed extension prints from `containers()`.
- The daemon protects whoever lent the Mac. It must not depend on `internal/remote`, extensions, the job queue or the network.
- The job dispatcher asks the daemon before every start and resume, and runs from the installed command, whose path the daemon spares.
- Nothing in the code may assume a specific Mac, user or address.
- Rule changes start in `internal/policy`, with a test.
- `internal/prepare` runs as root on someone else's Mac, and extensions may use `sudo` there: every step must be safe to repeat and must not damage what is already there.
- The app is a face of the same packages: what it knows and does lives in `internal/desktop`, with tests, and `app` only connects it to macOS. Names in `internal/desktop/state.go` and `app/frontend/src/api.ts` stay equal.
- Tests run with `TENTACLES_HOME` set to a temporary folder. They never read or change the person's own files, a login item or a real Mac.
- Run `make test` before finishing: `go vet ./...`, `go test -race ./...` and the frontend's checks. `make e2e` clicks through the screens.
- Test the daemon with `--dry-run`. Without it, it kills the job user's session, Claude Code included.
- The MCP server does not offer `on`, `off`, `setup`, `extend`, `deploy`, `add` or `clean`: only a person runs those.
- When a command is added or changed, also update `skill/SKILL.md` and the usage text in `main.go`.
