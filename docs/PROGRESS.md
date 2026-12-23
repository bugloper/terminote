# Implementation progress

| Milestone | State |
|---|---|
| M1 Foundation | Done |
| M2 Projects and tasks | Project create and list only |
| M3 Notes and editor | Not started |
| M4 Productivity | Not started |
| M5 Reliability and portability | Not started |
| M6 Release | Not started |

## M1

- Bootstrap, config, file logging, workspace created on first run.
- SQLite with WAL, foreign keys, busy timeout and transactional migrations.
- Tables for every entity in the specification. Only `workspaces` and
  `projects` are used by the app so far.
- Responsive layout, sidebar navigation with history, status bar, help, dark
  and light themes, mouse.
- Creating a project, in the TUI and the CLI. This belongs to M2; it came
  forward so that M1 exercises every layer with real data.

## Deliberately not there yet

- Config keys for features that do not exist (editor, autosave, Vim keys, week
  start, daily template, backup). Each arrives with its feature.
- FTS5 tables, which arrive with search in M4. An FTS index cannot safely use
  the implicit rowids of our UUID-keyed tables, because `VACUUM` may renumber
  them, so it needs its own integer-keyed document table.
- Ctrl+P and `/` are unbound until the palette and search exist.
- "Notes" under LIBRARY, because it duplicates "All Notes" under WORKSPACE.

## Known limits

- Every project row is rendered on each frame. That is fine for hundreds;
  the task and note lists should render only visible rows.
- `terminote.log` is never rotated. Only errors are logged.
- A task's section is not yet checked to belong to the task's project. M2 must
  enforce that when it adds task writes.
- Windows and Linux builds compile but have not been run.
