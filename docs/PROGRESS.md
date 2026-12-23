# Implementation progress

| Milestone | State |
|---|---|
| M1 Foundation | Done |
| M2 Projects and tasks | Done |
| M3 Notes and editor | Done |
| M4 Productivity: links, daily notes, calendar, dashboard, search, palette | Done |
| M5 Reliability and portability: CLI, backup, import, export, doctor | Done |
| M6 Release: cross-platform builds, docs | Builds done; no release published |

## Measured

On an Apple M1, with the benchmarks in the repository:

| What | Data | Time |
|---|---|---|
| Key press and full redraw | 10,000 tasks, 5,000 notes | 1–20 ms |
| Key press and redraw in the editor | a 20,000-line note | 1.4 ms |
| Load the workspace | 5,000 notes, 2,000 tasks | 29 ms |
| Full-text search | same | 5 ms |

## Known limits

- Windows and Linux builds compile but have not been run.
- Attachments are listed in the interface but added and saved with the CLI.
- Images in the preview are shown as links, not drawn.
- The Vim mode covers common motions and edits, not all of Vim.
- There is one workspace per database; use `--config` for another.
- If the terminal is closed in the instant an autosave is running and more was
  typed since, the newer text is kept as a "(conflict …)" copy.
