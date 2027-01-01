# Changelog

All notable changes to Tentacles. The format is [Keep a Changelog](https://keepachangelog.com).

## [Unreleased]

## [0.5.0] - 2027-01-01

### Added

- A cable between the Macs is used by itself when there is one, and Wi-Fi when there is not. A USB-C cable works, also the one that charges a MacBook, and so do Thunderbolt and Ethernet. The first time, macOS asks to allow the accessory. `tentacles status` and the app say which is in use.
- The guard ignores power that it recognises as coming from another Mac, through a cable between the two. It may not recognise every Mac, and this was not tried yet with the charger out, so do not count on jobs stopping then while the cable is in. Run `tentacles deploy` on a Mac that already had the guard.
- `tentacles run --image` runs a job in a container, in the same line as the other jobs. It needs an extension that runs containers: run `tentacles extend orbstack` again on a Mac that already had it.
- A Mac runs several jobs at once and queues the ones that do not fit, which start by themselves. `tentacles run --memory`, `tentacles pull --job`, and `jobs` says why one waits or is paused.
- Tentacles.app, a menu bar app: see your borrowed Macs and what each one runs, add a Mac, and install extensions without Terminal. The octopus's head is the Mac and each arm is a job. It moves while a job runs, also in the menu bar, unless you asked macOS for less motion. It follows light and dark.
- Connect Claude Desktop and Claude Code to your Macs from the app.
- The app updates itself from GitHub releases.
- The app says when job software, such as OrbStack, stopped on a Mac, and its check starts it. Run `tentacles extend orbstack` again on a Mac that already had it.

### Changed

- A new octopus as the icon.
- A Mac still on 0.4.0 must be updated before the app can show it: run the installer again, then `tentacles deploy`.
- `tentacles clean` also works while jobs run, and leaves them alone.
- Passwords and files only go to a Mac whose SSH key is already known. One added with `tentacles add` and never reached before is refused until you connect to it once with `ssh`.

## [0.4.0] - 2026-12-24

- The core only connects over SSH and runs jobs; software became extensions, including your own.

## [0.3.0] - 2026-12-24

- Everything is in English.

## [0.2.0] - 2026-12-24

- `tentacles setup` prepares a new Mac with one command.

## [0.1.0] - 2026-12-24

- Borrowed Macs that work only with the lid closed and on the charger, with jobs over SSH and an MCP server.
