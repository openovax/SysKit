# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.5.4] - 2026-12-05

### Changed

- The process tree lifts launchd or init: its children are the top-level
  rows, so each program and service is a row instead of one root that
  parents the machine. This holds even when another process is a root of
  its own, the page's count matches what the tree holds, and searching for
  launchd or init itself still shows it.

## [0.5.3] - 2026-12-05

### Changed

- Whole-machine network traffic leaves out interfaces that only copy
  traffic already counted: loopback, tunnels, bridges and virtual
  adapters. On a development machine loopback alone was nearly half the
  total.
- The process page opens as a sortable list; the tree is one click away,
  because on Unix one process parents the whole machine and a folded
  tree hid every other row.
- The Windows file scan learns this boot's handle type for files from a
  temporary file it holds, so it skips handles that cannot name a file
  instead of querying every one; a scan that cannot learn it stays
  unfiltered and slower.
- The CLI reads `--port` as decimal like the positional port, so `010`
  is ten in both; a connection search covers the remote side too; and
  `file owners` validates and scans the same trimmed path.
- Packaging requires the signed update archive only when the signing key
  is present, so a local `make package` works; CI collects from the
  runner's own machine and checks the packaged CLI's version; releases
  attach a SHA256SUMS verified from the files they publish, and a tag is
  built only after CI passed for its commit.
- The SSH page is documented in English, and the screenshots show the
  current app.

### Fixed

- The process list keeps every process whose executable or command line
  the system withholds. On Linux those are the kernel threads, which the
  scan had dropped from the table and from the overview's count.
- On macOS a file's holders are matched by the identity its descriptor
  holds, so a file renamed or deleted while open still answers, and
  another user's unreadable path no longer makes every answer partial.
- The overview's network card says when per-application counters could
  not be read this time instead of claiming the platform reports none,
  and a nettop sample whose rows all failed reads as a failed
  measurement, not as an empty ranking.
- The ports table no longer blanks the owner, parent, state and command
  line when a summary collection lands on it.
- The CLI says what happened: 6 when a collection returned nothing
  (overview, or a port query the scan could not answer), 5 when the port
  has no listener, and `--csv` is refused before the scan where a
  command has no list form.
- A process with no readable start time says "unknown" instead of a
  year-1 date, and the version comes from the module when no build flag
  sets one.
- Generating an SSH key creates the pair with O_EXCL: a name that
  appeared meanwhile is reported, never replaced. On the Hosts page,
  deleting one row no longer discards the other rows' unsaved edits.
- Leaving a page cancels the collection it started, a summary no longer
  blanks richer rows, the native menu bar follows the interface
  language, and export and settings failures are translated.

## [0.5.2] - 2026-12-02

### Changed

- Sidebar icons say what their pages are: Ports shows a plug, Hosts a
  host rack instead of the same document as Files, and Settings three
  sliders instead of a spoked circle that read as a sun.
- The sidebar keeps its mark and name closer to the pages: less padding
  above and below, no extra gap under the header, and a compact fold
  button, folded or not.

## [0.5.1] - 2026-12-02

### Changed

- MyGo's own controls speak the interface language: the update window,
  a search field's clear button and the standard menus follow the chosen
  or system language. A Chinese desktop no longer gets them in English.
- Updated MyGo to 0.11.1 and gopsutil to 4.26.11, with the crypto and
  compression modules they bring. The update brings faster layout and
  drawing, and an updater that refuses HTTP redirects, keeps an update's
  archive inside the app and stops unpacking at 8 GB.

### Fixed

- The overview's network card centres its received and sent figures and
  no longer carries the note below them.

## [0.5.0] - 2026-12-02

### Changed

- Messages are raised as toasts rather than page-level or in-dialog notice
  lines: successes show for a few seconds, errors stay longer and pause on
  hover. A changed server key raises an alert that must be acknowledged.
  Confirmations stay dialogs, and state such as a tunnel's status or a
  key's permissions stays where it is.

### Added

- An SSH page lists the machine's keys with their type, size, SHA256
  fingerprint, permissions and ssh-agent state, and generates isolated
  ed25519 or RSA keys per purpose under `~/.ssh/syskit`, readable only by
  their owner. Keys it did not generate are read-only until the edit
  dialog opens; there a key's name, comment, passphrase and permissions
  can change, every in-place rewrite keeps a timestamped copy of the key
  it replaced, a rename follows through to tunnel presets, a rename or
  delete is refused while the user's own config names the key, and it can
  be deleted after such a backup. An
  encrypted key keeps its passphrase unless a new one replaces it or the
  dialog's remove-passphrase option drops it. The Hosts view lists the
  blocks of `~/.ssh/config` and of the file this tool writes: it creates,
  edits and deletes its own blocks (Host, HostName, User, Port,
  IdentityFile), binds a key to any block, and leaves the user's own
  blocks read-only apart from one Include line it adds to that file, after
  a backup. The same view sets up passwordless login: it checks the server
  key against known_hosts, shows a key it does not know before it is
  trusted, refuses one that changed, appends the public key once, records
  the server key in known_hosts, and binds that key to the host locally so
  ssh uses it; it then verifies the setup with a key-only connection and
  says whether that worked. The check starts on the host's bound key
  with the password empty, so starting it checks the key login. It walks a connection step by step —
  resolve, connect, handshake, authenticate — with how long each took, in
  full and copyable, and names an unrecorded server key instead of
  offering an install. Tunnels of `-L`, `-R` and `-D`
  are presets the page lists with their kind in a column and starts and
  stops: it refuses a bind port already in
  use, asks before a tunnel listens beyond loopback, shows the process,
  its uptime and its last stderr line, and stops every tunnel it started
  when the app quits; a login the server refuses or a host key it does not
  know is named as such, pointing at passwordless setup or a check,
  and a log dialog shows a tunnel's whole command and output, ready to
  copy, with a test that dials a local listening port (a remote tunnel
  explains why it cannot be dialled here), reachable from the row and
  from the log dialog. Preset ports are checked before they are stored. Key choices are drop-downs, and a
  common-commands dialog lists the ssh lines for generating a key,
  installing one, logging in, forwarding locally, remotely and
  dynamically, keeping a connection alive, and reading the effective
  config, each ready to copy.

### Fixed

- Ending a process works on Windows: the confirmation offers the forced
  quit instead of only saying the polite request is unavailable, and
  ending a group of processes succeeds rather than failing each one.
- The interface follows the system language on a first run and can be set
  back to it; a language nobody chose is no longer saved as English.
- Changing any setting keeps the remembered window size instead of
  rewriting it to the default.
- A copy button reports only a copy that happened, and names what it
  copied rather than its whole value.
- The process tree folds the branches a search opened once the search
  changes, so the tree returns to what the person left open.
- File descriptors and handle numbers sort by value, so 9 comes before 10.
- The overview states the TCP port count once instead of repeating it as a
  "listening" count in the card and the CLI.
- Exporting the process table reads the command lines of every row without
  freezing the window.
- On macOS a failing `ps` is not retried for every process in a scan, and
  an `lsof` warning no longer drops the whole port list.
- A process scan in which every row was refused fails, and the CLI exits
  non-zero, instead of reporting an empty machine as a partial success.
- A detail read no longer moves the list's sampling baseline, and one that
  arrives after its row left the list is dropped.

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
