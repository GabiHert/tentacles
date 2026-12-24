<p align="center"><img src="assets/icon.svg" width="160" alt="An octopus holding two closed MacBooks"></p>

# tentacles

Turns borrowed Macs into extensions of your own. You send jobs over SSH, and each Mac works only while its lid is closed and its charger is connected. If someone opens the lid or unplugs it, a daemon kills every process of the job user and gives sleep back to macOS.

## Getting started

You need two Macs with Apple Silicon on the same network: **yours**, which sends the jobs, and the **borrowed** one, which runs them.

### 1. On the borrowed Mac, with its owner's permission

1. In System Settings > Users & Groups, create an **administrator** user just for jobs. Do not use the owner's account: tentacles kills everything this user is running.
2. In System Settings > General > Sharing, turn on **Remote Login** and allow access for that user.
3. Note the address shown there, such as `office-mac.local`.
4. Leave the Mac on its charger with the lid open.

### 2. On your Mac

Install the command:

```bash
curl -fsSL https://raw.githubusercontent.com/GabiHert/tentacles/main/install.sh | sh
```

Open a new Terminal window and prepare the borrowed Mac. `office` is the alias you will use for it, and `jobs` is the user from step 1:

```bash
tentacles setup office jobs@office-mac.local
```

The first time, SSH asks you to confirm the address (`yes`) and for the user's password. Then `sudo` asks for the same password. The rest is automatic:

- creates an SSH key if you have none, and turns off password login **for the job user only**;
- creates the `Jobs` volume, capped at 20 GB;
- installs OrbStack after checking its signature, capped at 4 GB of memory;
- installs the daemon, in maintenance for 1 hour;
- runs a test container, adds the Mac to your list and installs the Claude Code skill.

For other limits: `tentacles setup --disk 40 --memory 8 office jobs@office-mac.local`. If a step fails, fix the cause and run the same command again.

### 3. Start working

Close the borrowed Mac's lid, on its charger, and run on yours:

```bash
tentacles -m office on
```

It is ready when you see `mode: working`.

### Good to know

- **FileVault:** after a restart, the borrowed Mac stops at the password screen, and nothing runs until someone unlocks it.
- **Secrets:** FileVault does not protect the `Jobs` volume.
- **OrbStack:** free for personal use only. See its [license](https://docs.orbstack.dev/licensing).
- **Update:** run the installer again, then `tentacles -m office deploy`.
- **Remove:** on the borrowed Mac, `sudo tentacles uninstall` removes the daemon. OrbStack, the volume and the rule in `/etc/ssh/sshd_config.d/050-tentacles.conf` stay, for you to delete if you want.
- **Log:** `/var/log/tentacles.log`, on the borrowed Mac.

## Usage

```bash
cd my-project
tentacles macs
tentacles run --image node:22 -- sh -c "npm ci && npm test"
tentacles logs -f
tentacles pull dist
tentacles -m office jobs
```

The copy leaves out `.git`, `.env*`, `node_modules` and whatever `.gitignore` lists. Each Mac runs one job at a time. A job killed by the lid does not restart on its own yet.

`tentacles claude "question"` runs Claude Code on the borrowed Mac and prints JSON. Run `tentacles claude-login` once first: it installs Claude Code there and stores a token for your account.

## Modes

| Mode | When | What happens |
| --- | --- | --- |
| working | lid closed, on charger | jobs may run |
| stopped | lid open or no charger | everything the job user runs is killed |
| maintenance | `tentacles off`, for up to 1 hour | nothing is killed |

On the charger, sleep stays off even with the lid open. Otherwise the Mac would fall asleep as the lid closes. Without the charger, sleep goes back to normal in every mode.

**Careful:** "stopped" also ends the job user's own screen session, with any unsaved work. Run `tentacles off` before logging in as that user.

The daemon spares:

- the SSH connection and the `tentacles` command;
- a command that arrived over SSH less than 3 seconds ago;
- small macOS programs in `/System`, `/Library/Apple`, `/usr/libexec` and `/usr/sbin`.

## Using it from Claude

The skill that `setup` installs is enough for Claude Code. For Claude Desktop and other apps, the same binary has an MCP server. In Claude Desktop, open Settings > Developer > Edit Config, add this with the full path, and restart the app:

```json
{
  "mcpServers": {
    "tentacles": { "command": "/Users/you/.local/bin/tentacles", "args": ["mcp"] }
  }
}
```

The MCP server lists Macs, runs, follows and cancels jobs, brings results back and asks questions to the Claude Code over there. It leaves out `on`, `off`, `setup`, `deploy`, `add` and `clean` on purpose: those stay with you.

## Development

You need Go and Apple's command line tools.

```bash
go test -race ./...
go build -o tentacles .
./tentacles daemon --user "$USER" --dry-run --socket /tmp/tentacles.sock --state /tmp/tentacles-state.json
```

`--dry-run` reads the real sensors but only logs what it would do.

`TENTACLES_SLOW=1 go test ./internal/prepare` also tests creating the volume, on a disk image, and downloading OrbStack.

To publish a version, with `main` already pushed: `scripts/release.sh v0.4.0`.

| Folder | What it holds |
| --- | --- |
| `internal/policy` | the rules for each mode, with no side effects |
| `internal/daemon`, `sensors`, `procs` | the watch, the Mac's state and the kill |
| `internal/ctl` | the socket between the command and the daemon |
| `internal/macs` | the list of Macs and aliases |
| `internal/remote` | jobs, copies and Claude Code over SSH |
| `internal/mcpserver` | the MCP tools |
| `internal/prepare` | preparing a new Mac |
| `internal/install` | the LaunchDaemon |
| `skill` | the skill, embedded in the binary |
