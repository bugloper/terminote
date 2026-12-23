# TermiNote

A keyboard-first, local-first terminal app for projects, tasks and notes.
Everything is stored in one SQLite file on your machine; there is no account
and no network access.

**Status: milestone 1 of 6.** You can create and browse projects. Tasks, notes,
search and the rest are not built yet, and their screens say so. See
[docs/PROGRESS.md](docs/PROGRESS.md).

## Install

On macOS or Linux, with git and [Go](https://go.dev/dl/) 1.26 or newer (Go 1.21+
fetches the newer toolchain by itself):

```sh
curl -fsSL https://raw.githubusercontent.com/bugloper/terminote/master/install.sh | sh
```

This clones the source to a temporary directory, builds it, installs
`~/.local/bin/terminote` and starts it. Run it again to update.

From a checkout, use `make run`.

## Keys

| Key | Action |
|---|---|
| `j` / `k`, arrows | Move, or scroll |
| `g` / `G` | First / last |
| `enter` | Open |
| `esc` | Close dialog, or go back |
| `tab` / `shift+tab`, `h` / `l` | Change panel |
| `[` / `]` | Toggle sidebar / details |
| `n` | New project |
| `r` | Reload data, e.g. after using the CLI |
| `t` | Switch dark / light for this session |
| `?` | Help |
| `q`, `ctrl+c` | Quit |

The mouse works too: click to focus, select and open; scroll with the wheel.
Three panels are shown from 110 columns, two from 72, and one below that. The
minimum size is 40×12.

## Command line

```sh
terminote project create "Aurora" --description "Website and docs"
terminote project list --json
terminote completion zsh   # also bash and fish
```

## Configuration

`config.yaml` is optional. It is read from `~/Library/Application Support/terminote/`
(macOS), `~/.config/terminote/` (Linux) or `%AppData%\terminote\` (Windows), or
from the path given with `--config`. Unknown keys are reported as errors.

```yaml
theme: auto            # auto, dark, light
default_view: overview # overview, today, tasks, notes, calendar
mouse: true
timezone: local        # or an IANA name such as Asia/Tokyo
database:
  path: ""             # empty means the default below
  busy_timeout: 5s
```

## Data

| Platform | Default location |
|---|---|
| macOS | `~/Library/Application Support/terminote/terminote.db` |
| Linux | `~/.local/share/terminote/terminote.db` (honours `XDG_DATA_HOME`) |
| Windows | `%LOCALAPPDATA%\terminote\terminote.db` |

`terminote.log` sits next to the database. There is no backup command yet: to
copy the database by hand, quit TermiNote first.

## Development

`make -j check` runs formatting, vet and tests; `make race` adds the race
detector. `make generate` needs [sqlc](https://sqlc.dev).
