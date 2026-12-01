# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.4.0] - 2026-12-01

### Added

- The desktop app updates itself from signed releases: it checks GitHub
  shortly after launch and once a day, shows the release notes, and
  installs the update in place — from a delta when one is published —
  after checking its Ed25519 signature against the key built into the
  app. The update runs at the next start, and "download and install
  updates automatically" makes later versions install without asking.
  `mygo keygen`'s public key lives in `mygo.json`, and the release
  workflow signs with the `MYGO_UPDATER_PRIVATE_KEY` secret.

### Changed

- A release is built only from a commit whose CI passed: pushing a `v*` tag
  waits while a CI run is in flight and refuses a commit CI concluded
  against, or one CI never verified.

### Fixed

- The release workflow checks that every platform's signed update manifest
  and update archive are attached before it publishes, not only the
  installers.
- The settings page says updates are checked automatically, not only when
  asked.
- The menu bar follows a language change instead of keeping its old labels
  until the next launch.
- `make package` starts from an empty `dist/`, so a local run cannot carry
  an earlier version's files into a release.
- On macOS the update check sits after About in the application menu, where
  Mac apps keep it; elsewhere it stays in the View menu.

## [0.3.0] - 2026-12-01

### Added

- The Hosts page edits the system hosts file: mappings as editable rows
  (address, hostnames, comment, enabled) or as raw text. Everything nobody
  edits is written back byte for byte — line endings, a BOM, comments and a
  legacy encoding survive a save. Validation runs before the prompt and its
  findings open from one line in the save bar. A save asks the system for
  elevation, keeps a timestamped backup, replaces the file atomically, and
  refuses to overwrite a file changed since it was read.
- The elevated helper accepts only a request this tool wrote — a fixed name
  inside the user's temporary directory — and resolves the system's own
  hosts file from the system directory rather than from the environment. On
  Windows it shows the target, the size, the SHA-256 and the first lines
  before it writes, so the consent prompt's "SysKit" is answered by what the
  write is.

### Fixed

- Ending a process checks that it is the one the confirmation described: a
  PID the system reused in the meantime names another program, and the
  termination is refused instead of ending that program.
- The Files page collects only the question that was asked: typing a path
  or PID no longer starts periodic scans of half-typed text.
- A ports read withdraws the processes collection it replaced, so a failed
  ports read no longer leaves the Processes page's live refresh waiting for
  an answer that will not come.
- A connection read canceled by its caller is not cached and served to the
  next question as its failure.
- A settings file that cannot be written is reported, rather than the
  failure being silent.
- On macOS, unreadable targets in other users' processes no longer mark
  every "who holds this path" answer partial with a warning per path.
- CLI list commands exit 6 when the collection fails, as the exit-code
  table says, rather than exiting 1 like a usage error.

## [0.2.0] - 2026-11-30

### Added

- A release workflow that packages macOS, Windows and Linux builds on the
  tag's own runners, opens a draft release, and publishes it after every
  platform's assets are attached.
- The Files page offers, beside the process holding a path, ending that
  process or — on Windows — releasing the file by closing that process's
  handle on it. Both actions ask first, and release refuses SysKit's own
  process and another user's.

### Changed

- File scans report the handles an account may not read as a partial answer,
  summarized per cause, instead of failing the question; a process whose
  handle identity cannot be read is still named by its canonical path.
- Pushing a `v*` tag now builds and publishes that release; the workflow
  can still be dispatched to retry a tag that already exists.
- macOS releases ship a disk image per chip, `syskit-<version>-darwin-arm64.dmg`
  and `syskit-<version>-darwin-amd64.dmg`, instead of one universal image.
- Release assets share one name scheme — product, version, system,
  architecture, kind — so a download's name says what runs where:
  `syskit-0.1.0-linux-arm64.deb`, `syskit-0.1.0-windows-arm64-setup.exe`,
  `syskit-cli-0.1.0-darwin-amd64`. `scripts/package.sh` writes those names
  to `dist/`, so `make package` produces exactly what a release uploads;
  the CLI assets carry the version too, and a publish removes the
  release's pre-unification names.
- A release attaches only the installers, archives and the CLI; PKGBUILD,
  icons, desktop entries and the other loose build files stay out of it.
- The CLI beside the desktop app is named `syskit-cli`, so that copying it
  cannot replace the app executable on a case-insensitive filesystem.
- Windows checkouts use LF line endings, so the formatting gate compares
  the same files on every platform.
- Builds use Go 1.27.4, whose `net/http` carries the fix for GO-2026-6859
  that `govulncheck` reported against 1.27.3.

### Removed

- The file pages no longer show a lock-state column, and `lock_state` is
  gone from the CLI, CSV and JSON outputs: no supported platform could
  attribute byte-range locks to a process, so the column always read
  `unknown`.

### Fixed

- A check for updates started from the tray no longer also opens the
  window's dialog when the window is open: the answer appears on the
  card alone, and a card left open gives way to the window's dialog.
- The packaged desktop app reports the version in `mygo.json` instead of
  `dev`, and its update check asks GitHub for this repository's latest
  release instead of saying that no source is configured.
- The suite no longer needs `/tmp/x`, which existed only on one machine,
  and its waits now yield to the scheduler: a single-CPU runner completes
  the update checks and the clock-driven scan test.
- Windows tests no longer panic or misread their own fakes: the fake now
  initializes its process-time call counter and reports the handle
  snapshot's returned length, its object type snapshots rebase the name
  pointer into the caller's buffer the way NtQueryObject does, and
  decoding accepts a name anywhere inside the reported bytes.
- Tests that read `/proc` or assert Unix file modes no longer run on
  Windows, where neither exists.

## [0.1.0] - 2026-11-29

The first release: one Go engine, a CLI and a native desktop window over
the same services.

### Added

- CLI: `overview`, `process` (list, search, info), `port`, `network
  connections`, `file owners`, `file list`, `handle list`, `doctor` and
  `version`.
- Machine-readable output: `--json` with the collection's provenance
  (`collected_at`, `source`, `complete`, `warnings`) and `--csv` with one
  shared set of column definitions.
- Exit codes that separate usage errors, permission denied, unsupported
  platforms, timeouts, not found and failed collection.
- Desktop window on macOS, Linux and Windows with six pages: Overview,
  Processes, Ports, Network, Files, Settings.
- Per-application aggregation on the overview for CPU, memory, disk and
  network, with child processes rolled up.
- Clock-driven auto-refresh, on by default every 2 s, paused while the
  window is hidden or in the background.
- Ports grouped by application or by process tree.
- On-demand collection on the Files page, an export of what the search
  left, and ending a process the current user owns after a confirmation
  that names it.
- English and Chinese interface; appearance, language and refresh period
  remembered in a strictly parsed settings file.
- A tray menu with a non-activating update check card.
- Platform adapters for process, port, connection, file and handle
  collection on macOS, Linux and Windows, reporting unreadable processes
  as counts rather than per-process errors.

### Security

- Read-only CLI; the desktop app ends only processes the current user
  owns and never elevates.
- No collected data leaves the machine.
