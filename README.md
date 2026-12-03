# SysKit

[English](README.md) | [简体中文](README.zh-CN.md)

[![CI](https://github.com/openovax/syskit/actions/workflows/ci.yml/badge.svg)](https://github.com/openovax/syskit/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/Go-1.27.4-00ADD8?logo=go&logoColor=white)](go.mod)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)
[![Platforms](https://img.shields.io/badge/platforms-macOS%20%7C%20Linux%20%7C%20Windows-lightgrey)](#platform-support)

One engine, two interfaces, three desktop platforms.

SysKit inspects a running machine: which processes exist, who holds a port
open, which connections exist, which files and handles a process has open,
and what may be read without extra privileges. A Go core, a CLI, and a
native desktop window share one set of services.

![SysKit overview](docs/images/en/overview.png)

<sub>Screenshots are rendered by the test suite from fixture data, not
taken from a live session.</sub>

## Contents

- [What it does](#what-it-does-and-what-it-does-not)
- [Screenshots](#screenshots)
- [Install](#install)
- [Command line](#command-line)
- [Output formats](#output-formats)
- [Exit codes](#exit-codes)
- [Desktop app](#desktop-app)
- [Configuration](#configuration)
- [Architecture](#architecture)
- [Platform support](#platform-support)
- [Safety and limits](#safety-and-limits)
- [Development](#development)
- [Contributing and security](#contributing-and-security)
- [License](#license)

## What it does, and what it does not

Read-only by default. Every command the CLI ships lists, filters and
exports; it does not kill processes, close handles, unlock files or
elevate itself. The desktop window can end a process the current user
owns, or — on Windows — release a file by closing one of its handles,
each after a confirmation; its Hosts page can also save an edited hosts
file, and that one save asks the system for elevation; and its SSH page
manages keys in a directory it owns, showing keys it did not generate
read-only until their edit dialog opens — see
[Desktop app](#desktop-app). A system tool that changes
state before it can explain it is harder to trust than one that only
reports.

`syskit doctor` probes what this build may do on this machine, with the
evidence, so that "no such process" and "not allowed to see it" are told
apart.

## Screenshots

| Overview | Processes |
| --- | --- |
| ![Overview](docs/images/en/overview.png) | ![Processes](docs/images/en/processes.png) |
| **Ports** | **Network** |
| ![Ports](docs/images/en/ports.png) | ![Network](docs/images/en/network.png) |

## Install

### CLI with `go install`

Requires Go 1.27.4 or newer.

```sh
go install github.com/openovax/syskit/cmd/syskit@latest
```

### From source

```sh
git clone https://github.com/openovax/syskit.git
cd syskit
make build          # bin/syskit
make gui            # bin/syskit-gui
make run-gui        # build and open the window
```

The window and the CLI are separate binaries over the same code. The
desktop app is packaged with `make package` (see
[Build and package](#build-and-package)); tagged releases are built by the
**Release** workflow and published under
[Releases](https://github.com/openovax/syskit/releases).

## Command line

```sh
syskit version                      # what this build is
syskit overview                     # one page: counts, ports, top processes and apps
syskit doctor                       # what these privileges allow

syskit process list                 # every process
syskit process list --csv           # for a spreadsheet
syskit process list --name node     # filter by name, user, executable, command line or PID
syskit process search "3000"        # the search box, for a terminal
syskit process info 1234            # one process, every field

syskit port                         # every open port, with its owner
syskit port 8080                    # who holds port 8080
syskit port list --protocol tcp --port 8080
syskit port list --search udp       # filter what was collected

syskit network connections          # connections with a peer (listening is in port)

syskit file owners ./config.yaml    # which processes hold a path open
syskit file list 1234               # which files a process holds open

syskit handle list 1234             # a process's descriptors and handles
```

### Output formats

Every list command prints a table for people, or JSON and CSV for scripts:

```sh
syskit process list --json
syskit port list --csv > ports.csv
syskit file owners ./config.yaml --json
```

CSV columns are defined once, in `internal/export`, and the desktop's
Export button writes the same columns: a file from either opens the same
way.

JSON keeps the collection's provenance, so a script can tell a complete
answer from a partial one:

```json
{
  "data": [ ... ],
  "collected_at": "2026-11-28T05:04:09Z",
  "source": "gopsutil/process",
  "complete": false,
  "warnings": ["partial result: process scan: 255× invalid argument"]
}
```

`warnings` appears only when `complete` is `false`.

### Exit codes

| Code | Meaning |
| --- | --- |
| 0 | success |
| 1 | usage or other error |
| 2 | permission denied |
| 3 | unsupported on this platform |
| 4 | timed out or cancelled |
| 5 | not found (a process, or a port with no listener) |
| 6 | collection failed |

## Desktop app

`make run-gui`, or `bin/syskit-gui`. The sidebar has eight pages: Overview,
Processes, Ports, Network, Files, Hosts, SSH, Settings. The Files page
answers both questions about what a process holds: its open files and its
handles. The Hosts page edits the system hosts file, and is the one page
that asks for elevation, at the save.

- **Refresh follows a clock you own.** Live refresh is on by default every
  2 s, and pauses whenever the window is hidden or in the background; turn
  it off in Settings when you want a still picture. A tool that measures
  the machine must not become the load it is measuring.
- **Search filters what is held, and widens the next scan.** Typing narrows
  the rows already collected and starts nothing by itself; while text is in
  the box, the next refresh collects the whole process list, because a
  search reads command lines the table's periodic scan leaves out. The
  count in the header says how much is on screen and when it arrived.
- **A failure is visible.** A page shows `Failed: permission denied`
  rather than an empty table, and keeps the rows it had while a refresh
  runs.
- **The Files page asks first**, for both the files a process holds and
  its handles. Collecting every open file on a machine is exactly the scan
  this tool exists to avoid doing unasked.
- **Export CSV** writes the rows the search left, which is what is on
  screen.
- **The port page is one tree.** A program, the processes it runs, and the
  ports each holds, so a helper's socket is not hidden and the program's
  name is not repeated on every row. Groups start folded: the page opens on
  the applications that hold ports, and you open the one you want to read.
- **Ending a process** is a confirmation, never a click: the dialog names
  the process, its PID and its command line, and warns that unsaved work
  may be lost. Where the platform has a polite signal SysKit asks first
  (SIGTERM) and offers the forced signal only after that fails, as a
  separate decision; Windows has none, so it offers the forced quit with
  its warning instead.
- **Settings** covers the appearance (system, light, dark), the language
  (follow the system, English, 中文), the auto-refresh period, and the
  build's version and platform. Choices apply at once and are remembered.
- **Updates are signed releases.** The app checks GitHub for a newer
  version shortly after it starts and once a day, and the update window
  shows what changed, with Skip This Version and Remind Me Later. An
  update installs in place — from a delta when one is published — after
  its signature is checked against the key built into the app, and runs
  at the next start; ticking "download and install updates automatically"
  makes later versions install without asking, and an automatic install
  that fails is tried again at the next check. A build that cannot write
  where it is installed, such as one from a package manager, says so
  instead of updating.
- **SSH keys are listed, generated and bound to hosts.** The page reads
  `~/.ssh` and the keys it generated under `~/.ssh/syskit`: type, size,
  SHA256 fingerprint, permissions, and whether ssh-agent holds each. A key
  is read-only until its edit dialog opens; a generated key is isolated by
  purpose and readable only by its owner. The Hosts view creates, edits
  and deletes the Host blocks this tool writes (Host, HostName, User, Port,
  IdentityFile), binds a key to any block, and adds one `Include` line to
  `~/.ssh/config` for its own blocks, after a backup; the user's own
  blocks stay read-only. Passwordless login installs a key on a host only
  after showing the server key it does not know yet, records that key in
  known_hosts, and binds it to the host here so ssh and tunnels use it; a
  check walks the connection step by step with how long each step took.
  Tunnels of
  `-L`, `-R` and `-D` are presets the page starts and stops, with the
  process, its uptime and its last line shown; one that listens beyond
  loopback asks first, and every tunnel the app started stops with it. Key
  choices are drop-downs, and a common-commands dialog lists the ssh lines
  for the usual scenarios, ready to copy. See [docs/ssh.md](docs/ssh.md)
  for the page in detail.
- **The window opens where you ask.** A launcher can name the page, or ask
  a question directly: `SysKit --page ports`, `--file /var/log/system.log`,
  `--pid 1234`. An unknown page is an error listing the real ones, not a
  silent fallback.

## Configuration

Settings live in the user's configuration directory:

- macOS: `~/Library/Application Support/syskit/config.yaml`
- Linux: `~/.config/syskit/config.yaml`
- Windows: `%AppData%\syskit\config.yaml`

```yaml
auto_refresh: true
refresh_interval: 2s
tab: overview
theme: system
language: zh-Hans
window:
  width: 1180
  height: 760
```

The file is parsed strictly: an unknown key is an error that names the key,
because a typo that silently does nothing is worse than a message. A
missing file means the defaults, and a broken one is reported rather than
overwritten.

## Architecture

```
                 Desktop (MyGo native UI)
                          │
                          ▼
                  Service layer (Go)
                          │
                    Ports (interfaces)
                          │
                 Platform adapters
          Windows / Linux / macOS
                          ▲
                          │
                     CLI (Cobra)
```

The desktop and the CLI never reach past the services to a platform
adapter, and a platform adapter never knows that a UI exists.

### Layout

```
cmd/syskit/            CLI entrypoint
cmd/syskit-gui/        desktop entrypoint
internal/domain/       data models shared by every platform
internal/app/          the service container the two interfaces share
internal/ports/        the interfaces a platform must satisfy
internal/platform/     shared readers and the per-system adapters
internal/service/      the business logic, composed from providers
internal/cli/          commands, rendering, exit codes
internal/desktop/      the window's state and controller, with no UI types
internal/desktopui/    the MyGo view, a function of that state
internal/export/       CSV column definitions, shared by both interfaces
internal/config/       the settings file
```

Two boundaries matter. `domain` holds one model for three systems, because
the platforms disagree about nearly everything else. `ports` is the seam
where a platform is chosen at build time by build constraints, so no
business code asks which operating system it runs on.

## Platform support

| Capability | Linux | macOS | Windows |
| --- | --- | --- | --- |
| Processes | gopsutil / procfs | gopsutil / libproc | gopsutil / WinAPI |
| Ports and connections | gopsutil / procfs | lsof | gopsutil / IP Helper |
| File owners | `/proc/PID/fd` | libproc | handle table |
| Handles | file descriptors | file descriptors | system handles |

A whole-machine scan meets processes it may not read: macOS protects its
own, and another user's are off limits on Linux. That is normal and is
reported as a count per cause, not as one line per process.

## Safety and limits

SysKit ends only processes the current user owns, and it never elevates
itself to end someone else's: "not yours" is reported, not escalated. On
Windows it can also release a file by closing the handle one of those
processes holds on it, and it refuses that for its own process or another
user's. It does not force-delete anything. The file pages say which processes
hold a path open; they do not report byte-range locks, which these platforms
do not attribute to a process for an unprivileged caller.

The Hosts page is the one write aimed at a system file. A save asks the
system for elevation, and the elevated helper only accepts a request this
tool wrote — a fixed name in the user's temporary directory — for the
system's own hosts file, resolved from the system directory rather than from
the environment. On Windows the helper shows the target, the size, the
SHA-256 and the first lines before it writes, so the consent prompt's
"SysKit" is answered by what the write is. A save that would replace a file
changed since it was read is refused, and the previous file is kept beside
it as a timestamped backup.

## Build and package

```sh
make test           # the whole suite
make test-race      # with the race detector
make check          # vet and tests

make build-all      # the CLI for six platform/architecture pairs
make package PLATFORMS=darwin/arm64,darwin/amd64,windows/amd64
```

`make package` runs MyGo's own packaging: an app bundle and a disk image
per chip on macOS, an executable and installer on Windows, an executable
with a desktop entry and archives on Linux. Each package directory also
carries the CLI, as `syskit-cli` beside the app. The publishable files are
copied to `dist/` under their release names — `syskit-<version>-<os>-<arch>`,
with `-setup` for the Windows installer and `syskit-cli-<version>-<os>-<arch>`
for the CLI — so a release can be checked before it is tagged. The version
comes from `cmd/syskit-gui/mygo.json`; a release bumps it there and pushes a
`vX.Y.Z` tag, which builds on macOS, Windows and Linux, opens a draft, and
publishes it once every asset is attached. A tag is built only when CI has
passed for the commit it names: the release waits while a CI run is in
flight and refuses a commit CI concluded against.

The packaging step also signs the release for updates: with the
`MYGO_UPDATER_PRIVATE_KEY` secret it writes, beside each platform's
installers, an update archive, its deltas and `update-<platform>.json`,
which installed apps read from the release. The release workflow refuses
to build without that secret.

## Development

```sh
make tidy && make fmt && make check
```

Tests cover the state machine, the controller's cancellation and
single-flight rules, the settings file, the CSV writer, and the CLI's
output contracts. The desktop view is tested headless with MyGo's tester:
it builds real frames, clicks labels and reads the text back, so a test
about what is on screen is a test about what a person would see.

To see the pages without a display:

```sh
SYSKIT_SCREENSHOTS=/tmp/shots go test ./internal/desktopui -run Screenshots
SYSKIT_SCREENSHOTS=/tmp/shots SYSKIT_SCREENSHOTS_LANG=zh-Hans \
  go test ./internal/desktopui -run Screenshots
```

## Contributing and security

Contributions are welcome; see [CONTRIBUTING.md](CONTRIBUTING.md) for the
build, test and pull-request rules, and [SECURITY.md](SECURITY.md) for how
to report a vulnerability.

## License

Apache License 2.0 — see [LICENSE](LICENSE) and [NOTICE](NOTICE).

## Acknowledgments

- [MyGo](https://github.com/egoist/mygo) draws the desktop window.
- [gopsutil](https://github.com/shirou/gopsutil) reads processes, ports and
  resources on every platform.
