# Contributing to SysKit

Thanks for taking the time. SysKit is small on purpose: a change should
make one thing clearer, faster or safer, not add a subsystem.

## Before you start

- Open an issue for anything larger than a typo or a broken link, so the
  approach is agreed before the code is written.
- For a vulnerability, follow [SECURITY.md](SECURITY.md) instead of
  opening a public issue.

## Requirements

- Go 1.27.4 or newer. The code is pure Go; cgo is not needed.
- The desktop app builds for the host OS. CI builds and tests it on
  macOS, Linux and Windows.

## Get set up

```sh
git clone https://github.com/openovax/syskit.git
cd syskit
make build          # bin/syskit
make gui            # bin/syskit-gui
make run-gui        # build and open the window
```

## The gate

Every change must pass the same checks CI runs:

```sh
make tidy && make fmt && make check
```

`make check` is `go vet` plus `go test`. CI also fails on any file that
`gofmt -l cmd internal` lists, so run `make fmt` before pushing. Changes
to the controller, the model or the refresh loop should also pass
`make test-race`.

## Tests

Tests live next to the code they cover, and assert behavior rather than
internals:

- CLI tests check output contracts: the columns of a table, the JSON
  envelope, the exit code.
- The desktop view is tested headless with MyGo's tester, which builds
  real frames and reads the text back. Write the test in terms of what a
  person would see.
- The real-machine drive (macOS) reads the machine it runs on, not
  fixtures, and is skipped unless `SYSKIT_REAL=1` is set.

To look at a page without a display, render it to a PNG:

```sh
SYSKIT_SCREENSHOTS=/tmp/shots go test ./internal/desktopui -run Screenshots
SYSKIT_SCREENSHOTS=/tmp/shots SYSKIT_SCREENSHOTS_LANG=zh-Hans \
  go test ./internal/desktopui -run Screenshots
```

The translated run writes names like `overview-zh-Hans.png`. The renders
in `docs/images/` are kept per language: `docs/images/en/` and
`docs/images/zh/`, each holding the same five pages — `overview`,
`processes`, `ports`, `network`, `files` — with the language suffix
dropped. The READMEs pick the directory that matches their language; a
new page or a changed layout updates both.

## Where code goes

The layering is the point, and a change that crosses it needs a reason:

- `internal/domain` — one model for three platforms.
- `internal/ports` — the interfaces a platform adapter must satisfy.
- `internal/platform` — the adapters, one directory per OS. An adapter
  never knows a UI exists.
- `internal/service` — business logic composed from providers; no
  knowledge of the OS.
- `internal/cli` / `internal/desktop` / `internal/desktopui` — the two
  interfaces. Neither reaches past the services to an adapter.

Rules that are not negotiable:

- The CLI stays read-only: no command kills, closes, unlocks or elevates.
- The desktop app ends only processes the current user owns, and only
  after a confirmation that names the process.
- Text a person sees is added in both English and Chinese
  (`internal/i18n`), not hard-coded in one language.
- A new dependency needs a reason in the pull request; prefer the
  standard library.

## Commits

Write the subject as a sentence in the imperative, with no prefix, and
use the body to explain why the change is needed:

```
Aggregate the overview per application

Disk and network were reported per process, which made the page a list
of helpers. Roll child processes into the program that started them.
```

Keep a commit on one logical change. Do not commit build output: `bin/`
and `build/` are ignored on purpose.

## Pull requests

- One change per pull request; link the issue it closes.
- Say how it was tested, including the commands you ran.
- CI must be green. A review may ask for tests before the code is read
  in detail.
- Screenshots help for anything a person sees; include the old and the
  new image.

## License

SysKit is Apache-2.0. By contributing you agree that your contribution is
licensed under the same terms (inbound = outbound). There is no CLA.
