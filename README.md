# TermiNote

A keyboard-first, local-first terminal app for projects, tasks and Markdown
notes. Everything is stored in one SQLite file on your machine; there is no
account and no network access.

![Dashboard with overdue and upcoming tasks, project progress and recent notes](docs/images/overview.png)

- **Projects** with sections, milestones, dates and progress.
- **Tasks** with subtasks, priorities, tags, filters and bulk completion.
- **Notes** with a Markdown editor, live preview, autosave, `[[links]]`,
  backlinks and attachments.
- **Daily notes**, a calendar and a dashboard.
- **Full-text search** and a command palette.
- A scriptable **command line** with JSON output.
- **Backups**, and import and export as Markdown or JSON.

![A note being edited next to its live preview](docs/images/note.png)

| Project | Calendar |
|---|---|
| ![A project with nested tasks and notes](docs/images/project.png) | ![A month with due dates and an agenda](docs/images/calendar.png) |

## Install

On macOS or Linux, with git and [Go](https://go.dev/dl/) 1.26 or newer (Go 1.21+
fetches the newer toolchain by itself):

```sh
curl -fsSL https://raw.githubusercontent.com/bugloper/terminote/master/install.sh | sh
```

This clones the source to a temporary directory, builds it, installs
`~/.local/bin/terminote` and starts it. Run it again to update. The first start
after an update that changes the database saves a copy of it in the backup
directory. An older version refuses to open a newer database.

From a checkout, use `make run`. On Windows, use
`go build -o terminote.exe ./cmd/terminote`.

## First steps

Press `P` to create a project, `T` for a task, `N` for a note and `D` for
today's daily note. `ctrl+p` finds every command, `/` searches everything, and
`?` lists every key.

## Keys

| Key | Action |
|---|---|
| `j` / `k`, arrows, `g` / `G` | Move |
| `enter`, `esc` | Open, go back |
| `tab`, `h` / `l` | Change panel |
| `[` / `]` | Toggle sidebar / details |
| `n` | New item that suits the screen |
| `T` `N` `P` `S` `M` | New task, note, project, section, milestone |
| `e`, `d`, `A` | Edit, delete, archive or restore |
| `space` | Complete or reopen the selected or marked tasks |
| `a`, `s`, `p`, `m` | Add subtask, next status, next priority, mark |
| `J` / `K` | Reorder tasks and sections |
| `v`, `o`, `f` | Task view, sort order, filter |
| `t`, `r`, `q` | Theme, reload, quit |

In a note, `enter` starts writing and `esc` stops:

| Key | Action |
|---|---|
| `ctrl+e` | Edit, preview, or both side by side |
| `ctrl+s` | Save now (autosave does this for you) |
| `[[` | Complete a link to another note |
| `ctrl+g` | Follow the link at the cursor, creating the note if needed |
| `ctrl+f`, `ctrl+r` | Find, find and replace |
| `ctrl+t` | Make the line a checkbox, or tick it; a click ticks it too |
| `ctrl+b`, `alt+i` | Bold, italic |
| `ctrl+z` / `ctrl+y` | Undo, redo |
| `shift+arrows`, `ctrl+c` / `x` / `v` | Select, copy, cut, paste |

`ctrl+c` quits, except while text is selected in the editor, when it copies.

A task filter mixes words with `#tag`, `!high`, `@project-slug` and `is:done`.
Dates accept `2026-05-01`, `today`, `tomorrow`, `fri` and `+3`.

The mouse works too. Three panels are shown from 110 columns, two from 72, and
one below that. The minimum size is 40×12.

## Your text is safe

Notes are saved shortly after you pause, when you leave them, and when the app
ends, including when the terminal window is closed. If saving fails, the text
stays in the editor and is retried; if it still fails when you quit, it is
written to a `recovered-….md` file next to the database. If a note was changed
elsewhere while you were editing it, both versions are kept.

## Command line

```sh
terminote project create "Aurora" --description "Website and docs"
terminote task add "Draft the landing page" --project aurora --due fri -p high
terminote task list --today
terminote task done 1f0c9a2b
terminote note new "Ideas" --file ideas.md
terminote daily
terminote search landing
terminote task list --json
```

Lists show the last 8 characters of each id, which is enough to refer to an
item. Every command accepts `--json`. Destructive commands ask first; in scripts
pass `--yes`. See `terminote help` for all commands, and enable completion with
`terminote completion zsh` (also `bash` and `fish`).

## Backup, import and export

```sh
terminote backup create            # or: backup create FILE
terminote backup restore FILE      # backs up the current data first
terminote export markdown DIR      # notes and attachments as files
terminote export json FILE         # projects, tasks, notes, everything
terminote import markdown PATH...
terminote import json FILE
terminote note attachment add "Ideas" photo.png
terminote doctor                   # checks the database
```

A backup is also made once a day when the interface starts. Exports and backups
never overwrite an existing file, and an import adds everything or nothing.

## Configuration

`config.yaml` is optional, and the Settings screen changes the common options.
The file is read from `~/Library/Application Support/terminote/` (macOS),
`~/.config/terminote/` (Linux) or `%AppData%\terminote\` (Windows), or from the
path given with `--config`. Unknown keys are reported as errors.

```yaml
theme: auto            # auto, dark, light
default_view: overview # overview, today, tasks, notes, calendar
mouse: true
timezone: local        # or an IANA name such as Asia/Tokyo
week_start: monday     # or sunday
editor:
  mode: edit           # edit, preview, split
  autosave: true
  autosave_interval: 700ms
  vim: false           # basic Vim keys
daily_note:
  template: |          # {{date}} and {{weekday}} are filled in
    # {{weekday}}, {{date}}
backup:
  directory: ""        # empty means "backups" next to the database
  automatic: true
  keep: 7              # daily backups to keep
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

`terminote.log` sits next to the database. The data is not encrypted.

## Development

`make -j check` runs formatting, vet and tests; `make race` adds the race
detector and `make bench` the benchmarks. `make generate` needs
[sqlc](https://sqlc.dev). `make -j2 release VERSION=1.0.0` builds binaries for
every platform into `dist/`. See [docs/DECISIONS.md](docs/DECISIONS.md) and
[docs/PROGRESS.md](docs/PROGRESS.md).

## License

[MIT](LICENSE)
