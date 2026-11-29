# SysKit

One engine, two interfaces, three desktop platforms.

SysKit inspects a running machine: which processes exist, who holds a port
open, which connections exist, which files and handles a process has open,
and what may be read without extra privileges. A Go core, a CLI, and a
native desktop window share one set of services.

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

## What it does, and what it does not

Read-only by default. Every command the CLI ships lists, filters and
exports; it does not kill processes, close handles, unlock files or
elevate itself. The desktop window can end a process the current user
owns, after a confirmation — see Desktop app. A system tool that changes
state before it can explain it is harder to trust than one that only
reports.

`syskit doctor` probes what this build may do here, with the evidence, so
that "no such process" and "not allowed to see it" are told apart.

## Install and run

Requires Go 1.27 or newer.

```sh
git clone <repository> syskit
cd syskit
make build          # bin/syskit
make gui            # bin/syskit-gui
```

The window and the CLI are separate binaries over the same code.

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

`make run-gui`, or `bin/syskit-gui`. The sidebar has six pages: Overview,
Processes, Ports, Network, Files, Settings. The Files page answers both
questions about what a process holds: its open files and its handles.

- **Refresh is a choice, not a habit.** Nothing is scanned until you ask,
  and auto-refresh (2 s by default) is off until you turn it on in the
  sidebar. A tool that measures the machine must not become the load it is
  measuring.
- **Search filters, it does not collect.** Typing narrows what is already
  held; the count in the header says how much that is and when it arrived.
- **A failure is visible.** A page shows `Failed: permission denied`
  rather than an empty table, and keeps the rows it had while a refresh
  runs.
- **The Files page asks first**, for both the files a process holds and
  its handles. Collecting every open file on a machine is exactly the scan
  this tool exists to avoid doing unasked.
- **Export CSV** writes the rows the search left, which is what is on
  screen.
- **The port page groups.** Switch between grouping by application — one
  row per program, its helpers folded in — and by process tree, which shows
  who started the listener. Folders start open, so the ports are visible.
- **Ending a process** is a confirmation, never a click: the dialog names
  the process, its PID and its command line, and warns that unsaved work
  may be lost. SysKit asks politely first (SIGTERM) and offers the forced
  signal only after that fails, as a separate decision.
- **Settings** covers the appearance (system, light, dark), the language
  (English, 中文), the auto-refresh period, and the build's version and
  platform. Choices apply at once and are remembered.
- **The window opens where you ask.** A launcher can name the page, or ask
  a question directly: `SysKit --page ports`, `--file /var/log/system.log`,
  `--pid 1234`. An unknown page is an error listing the real ones, not a
  silent fallback.

Settings live in the user's configuration directory:

- macOS: `~/Library/Application Support/syskit/config.yaml`
- Linux: `~/.config/syskit/config.yaml`
- Windows: `%AppData%\syskit\config.yaml`

```yaml
auto_refresh: false
refresh_interval: 2s
tab: overview
theme: system
window:
  width: 1180
  height: 760
```

The file is parsed strictly: an unknown key is an error that names the key,
because a typo that silently does nothing is worse than a message. A
missing file means the defaults, and a broken one is reported rather than
overwritten.

## Build and package

```sh
make test           # the whole suite
make test-race      # with the race detector
make check          # vet and tests

make build-all      # the CLI for six platform/architecture pairs
make package PLATFORMS=darwin/universal,windows/amd64
```

`make package` runs MyGo's own packaging: an app bundle and disk image on
macOS, an executable and installer on Windows, an executable with a desktop
entry and archives on Linux. Each package also carries the CLI.

## Layout

```
cmd/syskit/            CLI entrypoint
cmd/syskit-gui/        desktop entrypoint
internal/domain/       data models shared by every platform
internal/ports/        the interfaces a platform must satisfy
internal/platform/     the adapters, one directory per system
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

## Platform notes

| Capability | Linux | macOS | Windows |
| --- | --- | --- | --- |
| Processes | gopsutil / procfs | gopsutil / libproc | gopsutil / WinAPI |
| Ports and connections | gopsutil / procfs | gopsutil / sysctl | gopsutil / IP Helper |
| File owners | `/proc/PID/fd` | libproc | handle table |
| Handles | file descriptors | file descriptors | system handles |

A whole-machine scan meets processes it may not read: macOS protects its
own, and another user's are off limits on Linux. That is normal and is
reported as a count per cause, not as one line per process.

File lock state is always `unknown`: this version enumerates open files, it
does not negotiate locks. Reporting "unlocked" for "not checked" would be a
lie a person could act on.

## Boundaries

SysKit ends only processes the current user owns, and it never elevates
itself to end someone else's: "not yours" is reported, not escalated. It
does not close handles, unlock files, or force-delete anything. File lock
state is always `unknown`, because this version enumerates open files
rather than negotiating locks — reporting "unlocked" for "not checked"
would be a lie a person could act on.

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
```
