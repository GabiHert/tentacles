<p align="center"><img src="assets/icon.svg" width="160" alt="The tentacles octopus"></p>

# tentacles

Connects your Mac to borrowed ones over SSH, so that you and Claude can run heavy jobs there. You send the jobs, and each Mac works only while its lid is closed and its charger is connected. If someone opens the lid or unplugs it, a daemon kills every process of the job user and gives sleep back to macOS.

## The menu bar app

Tentacles.app does from the menu bar what the command does in Terminal: it shows your borrowed Macs and their jobs, adds a Mac, installs extensions and connects Claude. It needs macOS 14 or later on Apple Silicon.

1. Download `Tentacles-vX.Y.Z-darwin-arm64.zip` from the [latest release](https://github.com/GabiHert/tentacles/releases/latest), open it and drag Tentacles into Applications.
2. Open it. The app is not notarized, so macOS blocks it the first time: in System Settings > Privacy & Security, choose **Open Anyway**.
3. Click the octopus in the menu bar and add a Mac. Prepare the borrowed Mac first, as in step 1 below.

The app updates itself from the releases on GitHub. Its fonts, Geist and Geist Mono, are under the SIL Open Font License, in `app/frontend/public/licenses`. The rest of this page is about the command, which is also inside the app at `Tentacles.app/Contents/MacOS/tentacles`.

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
- installs the daemon that protects the owner, in maintenance for 1 hour;
- adds the Mac to your list and installs the Claude Code skill on yours.

Nothing else is installed. If your jobs need more than macOS has, add it with [extensions](#extensions). If a step fails, fix the cause and run the same command again.

### 3. Start working

Close the borrowed Mac's lid, on its charger, and run on yours:

```bash
tentacles -m office on
```

It is ready when you see `mode: working`.

### Good to know

- **FileVault:** after a restart, the borrowed Mac stops at the password screen, and nothing runs until someone unlocks it.
- **Access:** jobs run directly on the borrowed Mac as the job user, which is an administrator. Send only code you trust.
- **Update:** run the installer again, then `tentacles -m office deploy`.
- **Remove:** on the borrowed Mac, `sudo tentacles uninstall` removes the daemon. The rule in `/etc/ssh/sshd_config.d/050-tentacles.conf`, `~/.tentacles` and whatever extensions installed stay, for you to delete if you want.
- **Log:** `/var/log/tentacles.log`, on the borrowed Mac.

## Usage

```bash
cd my-project
tentacles macs
tentacles run -- sh -c "npm ci && npm test"
tentacles logs -f
tentacles pull dist
tentacles -m office jobs
```

The copy leaves out `.git`, `.env*`, `node_modules` and whatever `.gitignore` lists. A job killed by the lid does not restart on its own yet.

### With a cable

Plug a cable between the two Macs and tentacles uses it by itself; take it out and it goes back to Wi-Fi. There is no address or setting to enter, and nothing else on either Mac changes its way. `tentacles status` and the app say which is in use.

- **Between the two Macs:** a USB-C cable, also the one that charges a MacBook. The first time, allow the accessory on both Macs when macOS asks: until then the cable makes no network. A Thunderbolt 3, 4 or 5 cable, with the lightning bolt on its plugs, is faster.
- **Ethernet:** an adapter on both Macs, joined by a cable or through the same router. If either is on Wi-Fi, that is no cable.
- **What gets faster:** copying the project and bringing results back and, a little, every command. The job itself does not.
- **The same Mac:** the cable is only another address. The SSH key saved for that Mac must match there too, or the cable is not used.
- **Taken out halfway:** jobs go on, since they do not depend on the connection. A copy goes on over Wi-Fi: files that arrived stay, and the one on its way is sent again. A job being sent gets in line once. `tentacles claude`, `check` and `cancel` say that the connection dropped, and are not repeated.
- **Power:** a Mac may give power to the other through the cable. The guard ignores power that it recognises as coming from another Mac, but it may not recognise every one. Keep the borrowed Mac on its own charger, and do not count on jobs stopping when that one is unplugged while the cable is in.

A cable is found by the Mac's `.local` name, with SSH on its usual port. Password steps, such as `setup`, `deploy` and `extend`, send the password the usual way.

### In a container

`tentacles run --image node:22 -- npm test` runs the command in a container of that image. It needs an extension that runs containers, such as `orbstack`, and the image is pulled if the Mac does not have it.

- The project folder is `/app`, and only what the job writes there stays. The rest goes with the container.
- A job that succeeded loses its container once its output is saved. One that failed keeps it for 24 hours, or until the disk is wanted. `--keep` keeps it until `tentacles clean`.
- Containers get no privileges and no Docker socket, only the job's folder. Each has a memory limit, without swap, and equal CPU weight.
- After a cut the container software is down. The next container job that waits starts it, through the extension's `check`, at most once every 2 minutes and never while the Mac is stopped.

### Several jobs at once

Each Mac runs as many jobs at once as fit, up to one per core, plain and container jobs in the same line. The others wait in line, and `tentacles jobs` says why; they start by themselves, also with nobody connected.

- **Memory:** the Mac keeps 2 GB or a fifth of its memory, whichever is more, and subtracts what the job user runs outside any job, such as OrbStack. A job needs what `tentacles run --memory 3` says, or what the same command took when it last succeeded, or else a first guess.
- **Containers:** they share the memory of the container software's own machine, less a little for itself. A container job must fit there and in the Mac's memory, and what containers were promised and do not use yet is not given to plain jobs. A container near its limit is paused rather than killed, unless you gave the number with `--memory`.
- **Running short:** macOS has no hard limit per job. When memory or disk runs short, the newest job is paused, and it goes on by itself. A job alone is never paused.
- **Folders:** a second job of a project, or one that waits, works in its own copy of the files as you sent them. `tentacles pull` reads the latest job's folder, or the one of `--job`.
- **Stopped:** while the lid is open or the charger is out, waiting jobs stay in line and go on once the Mac works again. After a restart of the Mac, they go on at your next command or when the app asks.

A build daemon that several jobs share, such as Gradle's or Bazel's, belongs to the job that started it: its memory is counted there and it ends with that job, which the others then notice.

What a job takes is measured over its whole process tree, and cancelling or pausing reaches it all. It does not reach a process that left the tree, its session and the job's folder before being seen and runs a program of macOS, nor what a job asks another program to run, such as a container or a simulator. For containers, use `--image`.

A job's own copy takes no space until something in it changes, but the disk used by jobs, as the app shows it, counts it in full.

`tentacles clean` leaves the folder of a job that has results of its own; `tentacles clean --projects` deletes those too.

`tentacles claude "question"` runs Claude Code on the borrowed Mac and prints JSON. To set it up, run `tentacles extend claude-code` and then `tentacles claude-login`, which stores a token for your account there.

## Extensions

An extension adds software to a borrowed Mac and knows how to check that it works.

```bash
tentacles extensions
tentacles extend disk-limit orbstack DISK_GB=40 MEMORY_GB=8
tentacles check
```

These come with tentacles:

| Name | What it adds |
| --- | --- |
| `claude-code` | Claude Code, for `tentacles claude` |
| `disk-limit` | a volume with a size limit for project copies, 20 GB by default. FileVault does not protect it, so keep secrets out |
| `orbstack` | containers, with 4 GB of memory by default. Install `disk-limit` first to cap their disk too. Free for personal use only: see its [license](https://docs.orbstack.dev/licensing) |

With `orbstack`, a job can run in a container: `tentacles run --image node:22 -- npm test`.

### Write your own

`tentacles extensions new node` creates `~/.config/tentacles/extensions/node.sh`. Fill in two shell functions:

```bash
# description: Node.js 22, from Homebrew

check() {
	node --version | grep -q '^v22'
}

install() {
	brew install node@22 && brew link --force node@22
}
```

Then run `tentacles extend node`. The script runs on the borrowed Mac, as the job user:

- `check` decides everything: `install` runs only if it fails, and the extension counts as installed only once it passes.
- `install` stops at the first command that fails, and may use `sudo`.
- An extension that needs both Homebrew and `sudo` should call `sudo` first, because Homebrew ends `sudo`'s memory of the password.
- `NAME=value` arguments reach the script as environment variables.
- A file with the name of a built-in extension replaces it.

A third function, `running()`, is optional. Write it for software that has to be running, not only installed:

```bash
running() {
	pgrep -q my-server
}
```

It succeeds when the software is up. `tentacles report` runs it every few seconds, so it must be quick, must only look and must never start anything. All of them together get 2 seconds; one that does not answer in time is killed and reported as unsure, and the app keeps what it knew. When it fails on a Mac that takes jobs, the app shows the software as stopped, and `check` is what should start it.

A fourth, `containers()`, is for software that runs containers. It prints the absolute path of a docker-compatible command and starts nothing; `run --image` uses that command. A line `# title: Name` says how the Mac names the software while a job waits for it.

```bash
containers() {
	command -v docker
}
```

A Mac that got `orbstack` from an older version needs `tentacles extend orbstack` once more to get its `running()` and `containers()`.

`check` alone is useful too, to validate anything a job depends on. `tentacles check` runs the checks of everything installed on that Mac, and `orbstack`'s starts OrbStack if it is not running.

## Modes

| Mode | When | What happens |
| --- | --- | --- |
| working | lid closed, on its own charger | jobs may run |
| stopped | lid open or no charger | everything the job user runs is killed |
| maintenance | `tentacles off`, for up to 1 hour | nothing is killed |

A cut stops all of it, job software such as OrbStack included, and nothing starts it again until it is needed. When the Mac is back in `working`, a waiting `--image` job starts it. A plain job that uses containers by itself fails until you run `tentacles check`, or check the extension in the app, which shows it as stopped.

On the charger, sleep stays off even with the lid open. Otherwise the Mac would fall asleep as the lid closes. Without the charger, sleep goes back to normal in every mode.

The daemon also keeps the last 20 times it stopped the jobs, and why (lid or charger), and measures the processor, the memory and the disk used by jobs, apart from the watch.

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

The MCP server lists Macs, runs, follows and cancels jobs, brings results back and asks questions to the Claude Code over there. It leaves out `on`, `off`, `setup`, `extend`, `deploy`, `add` and `clean` on purpose: those stay with you.

## Development

You need Go, Node and Apple's command line tools. `make test` runs the Go and frontend checks, and `make build` leaves the signed app in `build/bin`.

```bash
make test
make build
go build -o tentacles .
./tentacles daemon --user "$USER" --dry-run --socket /tmp/tentacles.sock --state /tmp/tentacles-state.json
```

`--dry-run` reads the real sensors but only logs what it would do.

With `TENTACLES_HOME` set, the configuration, the SSH key and the known hosts live in that folder instead of yours, which is how tests stay away from them.

To publish a version, write its notes under `[Unreleased]` in `CHANGELOG.md`, commit on `main` and run `make release V=v0.5.0`. It tests, builds, tags, pushes and publishes the app, the command and their checksums.

| Folder | What it holds |
| --- | --- |
| `internal/policy` | the rules for each mode, with no side effects |
| `internal/daemon`, `sensors`, `procs` | the watch, the Mac's state and the kill |
| `internal/ctl` | the socket between the command and the daemon |
| `internal/macs` | the list of Macs and aliases |
| `internal/remote` | everything done over SSH, from your Mac |
| `internal/wired` | finding the other Mac at the end of a cable |
| `internal/jobs` | running jobs and the queue, on the borrowed Mac |
| `internal/stats`, `report` | how busy the borrowed Mac is, and what it tells yours |
| `internal/extensions` | finding extensions, and the built-in ones |
| `internal/mcpserver` | the MCP tools |
| `internal/prepare` | SSH rules and daemon on a new Mac |
| `internal/install` | the LaunchDaemon |
| `skill` | the skill, embedded in the binary |
| `app` | Tentacles.app: the wiring, and its pages in `app/frontend` |
| `internal/desktop` | what the app knows and does, with no window; `fakemac` pretends to be borrowed Macs for tests and the demo |
| `internal/menubar`, `native` | the menu bar item, the popover, notifications and other macOS parts |
| `internal/claudeapps` | connecting Claude Desktop and Claude Code |
| `internal/update` | the app's own updates |
| `cmd/tentacles-devserver` | the app's pages in a browser, with fake Macs |
