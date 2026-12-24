---
name: tentacles
description: Runs heavy jobs (tests, builds, training, containers) on other Macs on the home network, with the tentacles command. Use when the user asks to run something on another Mac, a borrowed Mac, a tentacle, a Mac known by its alias, or anywhere but this Mac; to see or cancel those jobs; or to have the Claude Code on another Mac check or clean something.
---

# Borrowed Macs

Each Mac on the list belongs to someone else. It works only while its lid is closed and its charger is connected. If someone opens the lid or unplugs it, everything is killed at once, and that is expected.

`tentacles macs` lists the aliases, the mode of each Mac and the default one. Every command below goes to the default Mac; for another, put `-m <alias>` right after `tentacles`.

## Run a job

1. `tentacles macs`. Choose a Mac in `working`. If it is `stopped`, ask the user to close its lid and connect the charger. In `maintenance` the job runs, but tell the user that the watch is paused.
2. In the project folder: `tentacles run --image node:22 -- sh -c "npm ci && npm test"`. It prints the job name and returns at once.
3. `tentacles jobs` shows the state. `tentacles logs <job>` shows the output. `tentacles logs -f <job>` waits until the end, so run it in the background.
4. `tentacles pull <path>` brings a result back, such as `tentacles pull dist`. It overwrites local files of the same name.

Good to know:

- The folder becomes `/app` in the container. `.git`, `.env*`, `node_modules` and whatever `.gitignore` lists are left out.
- Each Mac runs one job at a time. Its memory and disk are capped and may be small.
- A killed job does not restart on its own. `Exited (0)` in `tentacles jobs` is success. Another code is a failure or a kill; `tentacles status` helps tell them apart.
- `no answer` means the Mac is asleep, off the network, waiting for a password after a restart, or does not have tentacles installed. Tell the user instead of retrying.

## Claude Code on the other Mac

`tentacles claude "question"` runs `claude -p` there, in the user's home folder, and prints JSON. The answer is in `result`, and `is_error` says whether it failed.

- Without options, anything that needs approval is denied. Good for checks: `tentacles claude "What takes the most space in ~/Library/Caches? Do not delete anything."`
- To change something, allow only what is needed, such as `--allowedTools "Bash(brew cleanup:*)"`. First show the user what will change and wait for a yes.
- Never use `--dangerously-skip-permissions`: the Mac belongs to someone else.
- If it says it is not set up, ask the user to run `tentacles claude-login`.

## Prepare a new Mac

`tentacles setup <alias> <user@mac.local>` does everything but asks for passwords. Do not run it yourself: give the user the command to run in Terminal. Before that, on the new Mac, they must create an administrator user just for jobs and turn on Remote Login.

## Only when the user asks

- `tentacles on`: with the lid open, it ends the user's session there, with any unsaved work.
- `tentacles off`: pauses the owner's protection for 1 hour.
- `tentacles cancel`, `clean`, `setup`, `claude-login`, `deploy`, `add`, `use` and `remove`.

Before sending a project that looks like it belongs to the user's employer, ask whether that is allowed. Never send secrets: the jobs disk may not be protected by a password.
