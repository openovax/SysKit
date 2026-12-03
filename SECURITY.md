# Security policy

## Supported versions

| Version | Supported |
| --- | --- |
| 0.5.x | Yes |

Only the latest release receives fixes.

## Reporting a vulnerability

Please report privately through GitHub's private vulnerability reporting:

<https://github.com/openovax/syskit/security/advisories/new>

Do not open a public issue, and do not test against machines you do not
own or have permission to inspect.

A useful report includes:

- the output of `syskit version`, and the operating system;
- what a person could do that they should not be able to do, and the
  privilege it takes;
- the smallest steps that show it, and any log or output involved;
- whether the CLI, the desktop app, or both are affected.

We aim to acknowledge a report within 7 days and to agree on a fix and a
disclosure date with the reporter. Credit is given in the release notes
unless you prefer otherwise.

## Scope

In scope:

- privilege boundaries: reading data or acting on processes the current
  user does not own, or elevating without being asked;
- injection through names, paths, command lines or PIDs that reach a
  shell, a file format (CSV, JSON) or the window;
- handling of untrusted input: the settings file, launcher arguments,
  files read from the machine;
- vulnerabilities in dependencies, as reported by `govulncheck`.

Out of scope, because they are documented behavior:

- processes or files a whole-machine scan cannot read without extra
  privileges are reported as partial results with warnings;
- byte-range locks are not reported: these platforms do not attribute
  them to a process for an unprivileged caller;
- the CLI cannot end a process, and the desktop app ends only processes
  the current user owns, after confirmation;
- attacks that require running a modified binary.
