---
name: tentacles
description: Runs heavy jobs (tests, builds, training) on other Macs on the home network, with the tentacles command. Use when the user asks to run something on another Mac, a borrowed Mac, a tentacle, a Mac known by its alias, or anywhere but this Mac; to see or cancel those jobs; or to have the Claude Code on another Mac check or clean something.
---

# Borrowed Macs

Each Mac on the list belongs to someone else. It works only while its lid is closed and its charger is connected. If someone opens the lid or unplugs it, everything is killed at once, and that is expected.

`tentacles macs` lists the aliases, the mode of each Mac and the default one. Every command below goes to the default Mac; for another, put `-m <alias>` right after `tentacles`.

## Run a job

1. `tentacles macs`. Choose a Mac in `working`. If it is `stopped`, ask the user to close its lid and connect the charger. In `maintenance` the job runs, but tell the user that the watch is paused.
2. In the project folder: `tentacles run -- sh -c "npm ci && npm test"`. It prints the job name and, without `--image`, returns at once, with `waiting: why` when the job has to wait its turn. Add `--memory 3` before `--` if the job needs about 3 GB.
3. `tentacles jobs` shows the state. `tentacles logs <job>` shows the output. `tentacles logs -f <job>` waits until the end, so run it in the background.
   To run it in a container instead, add `--image <image>`, such as `tentacles run --image node:22 -- npm test`. The folder is `/app` there, and only what the job writes in it stays. `--keep` keeps the container until the jobs are cleaned. It needs an extension that runs containers; if there is none, the command says which to add. With `--image`, `run` waits until the command starts, which may take a download, so allow for it or run it in the background.
4. `tentacles pull <path>` brings a result back, such as `tentacles pull dist`, from the latest job's folder; `--job <job>` picks another. It overwrites local files of the same name.

Good to know:

- Without `--image`, the job runs directly on macOS, in a copy of the folder. Keep its changes inside that folder. `.git`, `.env*`, `node_modules` and whatever `.gitignore` lists are left out.
- A Mac runs as many jobs at once as fit and queues the rest, which start by themselves. Do not send a job again because it waits. It may have little memory and disk.
- A second job of a project, or one that waits, works in its own copy of the files.
- The state in `tentacles jobs` is `starting` (a container job whose image is coming or whose container is being made), `running`, `waiting: why`, `paused: why` (it goes on by itself), `succeeded`, `cancelled`, `failed (exit code N)`, `killed` or `interrupted`. `cancelled` means someone ran `tentacles cancel`. The last two usually mean that someone opened the lid or unplugged the Mac. The job does not restart on its own.
- The other Mac may lack a tool the job needs, such as Node or Docker. `tentacles check` shows what was added to it and whether it works; see Extensions below.
- A cut (lid opened or charger unplugged) also stops job software such as OrbStack, and nothing starts it again by itself. If a job then fails with container errors, such as `Cannot connect to the Docker daemon` from a plain job (an `--image` job starts the software itself), run `tentacles check`: it starts what is not running. Do it only while the Mac is in `working` or `maintenance`.
- `tentacles status` ends with the connection: `cable`, `Wi-Fi` or `network`. A cable between the Macs is used by itself. To copy a large project, suggest a cable: any USB-C one works, once the accessory is allowed on both Macs, and a Thunderbolt one is faster.
- `no answer` means the Mac is asleep, off the network, waiting for a password after a restart, or does not have tentacles installed. Tell the user instead of retrying.

## Extensions

Extensions add software to a Mac. `tentacles extensions` lists them. If a job needs a tool that none adds, write one: `tentacles extensions new <name>` creates a file with two shell functions, `check` and `install`, for you to fill in. Show it to the user, then give them the command `tentacles extend <name>` to run in Terminal: it installs software on someone else's Mac and may ask for a password, so do not run it yourself.

With the `orbstack` extension, jobs can run in containers: `tentacles run --image node:22 -- npm test`.

## Claude Code on the other Mac

`tentacles claude "question"` runs `claude -p` there, in the user's home folder, and prints JSON. The answer is in `result`, and `is_error` says whether it failed.

- Without options, anything that needs approval is denied. Good for checks: `tentacles claude "What takes the most space in ~/Library/Caches? Do not delete anything."`
- To change something, allow only what is needed, such as `--allowedTools "Bash(brew cleanup:*)"`. First show the user what will change and wait for a yes.
- Never use `--dangerously-skip-permissions`: the Mac belongs to someone else.
- If it says it is not set up, ask the user to run `tentacles extend claude-code` and then `tentacles claude-login`.

## Prepare a new Mac

`tentacles setup <alias> <user@mac.local>` connects to it but asks for passwords. Do not run it yourself: give the user the command to run in Terminal. Before that, on the new Mac, they must create an administrator user just for jobs and turn on Remote Login.

## Only when the user asks

- `tentacles on`: with the lid open, it ends the user's session there, with any unsaved work.
- `tentacles off`: pauses the owner's protection for 1 hour.
- `tentacles cancel`, `clean`, `setup`, `extend`, `claude-login`, `deploy`, `add`, `use` and `remove`.

Before sending a project that looks like it belongs to the user's employer, ask whether that is allowed. Never send secrets.
