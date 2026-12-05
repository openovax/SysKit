# SysKit

[English](README.md) | [简体中文](README.zh-CN.md)

[![CI](https://github.com/openovax/syskit/actions/workflows/ci.yml/badge.svg)](https://github.com/openovax/syskit/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/openovax/syskit?display_name=tag&sort=semver)](https://github.com/openovax/syskit/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.27.4-00ADD8?logo=go&logoColor=white)](go.mod)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)
[![Platforms](https://img.shields.io/badge/platforms-macOS%20%7C%20Linux%20%7C%20Windows-lightgrey)](#platform-support)

**A cross-platform system inspector with a CLI and a native desktop app.**

SysKit shows which processes exist, who holds a port open, which connections
exist, and which files and handles a process has open — and what may be read
without extra privileges. A Go core, a read-only CLI, and a native desktop
window share one set of services on macOS, Linux and Windows.

![SysKit overview](docs/images/en/overview.png)

<sub>Screenshots are rendered by the test suite from fixture data, not taken
from a live session.</sub>

## Contents

- [Features](#features)
- [Install](#install)
- [Quick start](#quick-start)
- [Screenshots](#screenshots)
- [Command line](#command-line)
- [Desktop app](#desktop-app)
- [Configuration](#configuration)
- [Platform support](#platform-support)
- [Safety and limits](#safety-and-limits)
- [Architecture](#architecture)
- [Development](#development)
- [Contributing and security](#contributing-and-security)
- [License](#license)

## Features

- **Processes** — every process with CPU, memory, disk and connection
  counts; as a table or a parent/child tree, with search, sorting and a
  details panel. The desktop window can end a process the current user
  owns, after a confirmation that names it.
- **Ports and connections** — listening TCP and UDP sockets with their
  owner, grouped by program and process; connections with a peer, kept
  apart from listeners.
- **Files and handles** — which processes hold a path open, which files a
  process holds, and the descriptors and handles behind them. On Windows
  the window can release a file by closing one of those handles.
- **Overview** — counts, host-wide network traffic, and the applications
  using the most CPU, memory and disk, with child processes rolled into
  the program that started them.
- **Read-only CLI** — filters, JSON with collection provenance, CSV and
  documented exit codes. No command kills, closes, unlocks or elevates.
- **Hosts editor** — edit the system hosts file as rows or raw text; the
  one save asks for elevation, validates first, keeps a backup and refuses
  to overwrite a file changed since it was read.
- **SSH workspace** — list and generate keys, edit them with backups, bind
  keys to host blocks, set up passwordless login, verify a connection step
  by step, and run local, remote and dynamic tunnels.
- **Signed updates** — the desktop app updates from signed release
  manifests, from a delta when one is published, and runs the new version
  at the next start.

## Install

Prebuilt apps and CLIs are attached to every
[release](https://github.com/openovax/syskit/releases/latest):

| Platform | Asset |
| --- | --- |
| macOS (Apple Silicon / Intel) | `syskit-<version>-darwin-arm64.dmg` / `-amd64.dmg` |
| Windows (x64 / arm64) | `syskit-<version>-windows-amd64-setup.exe` / `-arm64-setup.exe` |
| Linux (x64 / arm64) | `.deb`, `.rpm`, and a `.tar.gz` archive |
| CLI (all platforms) | `syskit-cli-<version>-<os>-<arch>` |

On macOS, open the disk image and drag SysKit to Applications. The Windows
installer is per-user and remembers the folder chosen; on Linux install the
package with your package manager or unpack the archive. The CLI is a
separate binary: put it on `PATH` (chmod `+x` on Unix).

Release binaries are not signed with an Apple or Microsoft certificate:
macOS bundles are ad hoc-signed and Windows installers are unsigned, so the
system may ask you to confirm the first launch.

### CLI with `go install`

Requires Go 1.27.4 or newer:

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

Without `make`:

```sh
go build -o bin/syskit ./cmd/syskit
go build -o bin/syskit-gui ./cmd/syskit-gui
./bin/syskit-gui
```

The desktop app is packaged with `make package`; tagged releases are built
by the **Release** workflow.

## Quick start

```sh
syskit doctor                    # what these privileges allow
syskit overview                  # counts, ports, top applications
syskit process list --name node  # find processes
syskit port 8080                 # who holds a port
```

Open SysKit for the same data in a window. The sidebar has eight pages:
Overview, Processes, Ports, Network, Files, Hosts, SSH, Settings.

## Screenshots

| Processes | Ports |
| --- | --- |
| ![Processes](docs/images/en/processes.png) | ![Ports](docs/images/en/ports.png) |
| **Network** | **Files** |
| ![Network](docs/images/en/network.png) | ![Files](docs/images/en/files.png) |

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

The overview's `top_cpu_processes` and `top_memory_processes` are ranked from
its summary scan: name, PID and usage only. `syskit process info` reads the
user, command line, threads and state of one PID.

A single command reads the counters once. `cpu_percent` in one-shot output is
therefore the process's lifetime average rather than this instant, and a
per-second disk or network rate has no earlier sample to subtract; the
desktop window samples twice and shows the interval.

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

The window has eight pages. The Files page answers both questions about
what a process holds — its open files and its handles — and the Hosts page
edits the system hosts file, the one page that asks for elevation, at the
save.

- **Refresh follows a clock you own.** Live refresh is on by default every
  2 s and pauses whenever the window is hidden or in the background; turn
  it off in Settings when you want a still picture.
- **Search filters what is held, and widens the next scan.** Typing narrows
  the rows already collected and starts nothing by itself; while text is in
  the box, the next refresh collects the whole process list, because a
  search reads command lines the periodic scan leaves out.
- **Failures are visible.** A page shows why it could not answer instead of
  an empty table, and keeps the rows it had while a refresh runs.
- **The Files page asks first**, for both the files a process holds and its
  handles: collecting every open file on a machine is the scan this tool
  exists to avoid doing unasked.
- **Export CSV** writes the rows the search left, which is what is on
  screen.
- **The port page is one tree.** A program, the processes it runs, and the
  ports each holds, opened one program at a time.
- **Ending a process** is a confirmation, never a click. Where the platform
  has a polite signal SysKit asks first (SIGTERM) and offers the forced
  signal only after that fails; Windows has none, so it offers the forced
  quit with its warning instead.
- **Settings** covers the appearance (system, light, dark), the language
  (follow the system, English, 中文), the auto-refresh period, and the
  build's version and platform.
- **Updates are signed releases.** The app checks GitHub shortly after it
  starts and once a day, shows what changed, and installs in place — from
  a delta when one is published — after checking the signature against the
  key built into the app. Ticking "download and install updates
  automatically" installs later versions without asking. A build that
  cannot write where it is installed says so instead of updating.
- **SSH** lists keys and generates isolated ones, edits them with backups,
  manages the Host blocks this tool writes, sets up passwordless login
  (showing an unknown server key before trusting it, then recording it in
  known_hosts), verifies connections step by step, and runs `-L`, `-R` and
  `-D` tunnels with logs and a local dial test. See
  [docs/ssh.en.md](docs/ssh.en.md); the Chinese original is
  [docs/ssh.md](docs/ssh.md).
- **The window opens where you ask.** `SysKit --page ports`,
  `--file /var/log/system.log`, `--pid 1234`. An unknown page is an error
  listing the real ones, not a silent fallback.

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

`language` can be left empty to follow the system. The file is parsed
strictly: an unknown key is an error that names the key, because a typo
that silently does nothing is worse than a message. A missing file means
the defaults, and a broken one is reported rather than overwritten.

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
user's. It does not force-delete anything. The file pages say which
processes hold a path open; they do not report byte-range locks, which
these platforms do not attribute to a process for an unprivileged caller.

The Hosts page is the one write aimed at a system file. A save asks the
system for elevation, and the elevated helper only accepts a request this
tool wrote — a fixed name in the user's temporary directory — for the
system's own hosts file, resolved from the system directory rather than
from the environment. On Windows the helper shows the target, the size, the
SHA-256 and the first lines before it writes. A save that would replace a
file changed since it was read is refused, and the previous file is kept
beside it as a timestamped backup.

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

## Development

```sh
make tidy && make fmt && make check   # vet and tests
make test-race                        # the race detector
```

Tests cover the state machine, the controller's cancellation and
single-flight rules, the settings file, the CSV writer, and the CLI's
output contracts. The desktop view is tested headless with MyGo's tester:
it builds real frames, clicks labels and reads the text back.

To see the pages without a display:

```sh
SYSKIT_SCREENSHOTS=/tmp/shots go test ./internal/desktopui -run Screenshots
SYSKIT_SCREENSHOTS=/tmp/shots SYSKIT_SCREENSHOTS_LANG=zh-Hans \
  go test ./internal/desktopui -run Screenshots
```

### Packaging and releases

```sh
make build-all      # the CLI for six platform/architecture pairs
make package PLATFORMS=darwin/arm64,darwin/amd64,windows/amd64
```

`make package` runs MyGo's packaging: an app bundle and a disk image per
chip on macOS, an executable and per-user installer on Windows, an
executable with a desktop entry and archives on Linux. The build directory
also carries the CLI as `syskit-cli`; in a release it is uploaded as its own
`syskit-cli-…` asset rather than inside the installer. Publishable files are copied to `dist/`
under their release names, with `-setup` for the Windows installer.

The version comes from `cmd/syskit-gui/mygo.json`. A release bumps it
there and pushes a `vX.Y.Z` tag, which builds installers and archives for
macOS, Windows and Linux, opens a draft, and publishes it once every asset
is attached. A tag is
built only when CI has passed for the commit it names, and the packaging
step signs the update manifests and archives with the
`MYGO_UPDATER_PRIVATE_KEY` secret; the release workflow refuses to build
without it.

## Contributing and security

Contributions are welcome; see [CONTRIBUTING.md](CONTRIBUTING.md) for the
build, test and pull-request rules, and [SECURITY.md](SECURITY.md) for how
to report a vulnerability. The CLI stays read-only, the desktop app acts
only on processes the current user owns, and every string is added in both
English and Chinese.

## License

Apache License 2.0 — see [LICENSE](LICENSE) and [NOTICE](NOTICE).

## Acknowledgments

- [MyGo](https://github.com/egoist/mygo) draws the desktop window.
- [gopsutil](https://github.com/shirou/gopsutil) reads processes, ports and
  resources on every platform.
