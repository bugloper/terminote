# Architectural decisions

**Dependencies point inwards.** `domain` knows nothing of SQL or Bubble Tea and
defines the repository interfaces; `application` holds use cases;
`infrastructure/database` implements the interfaces; `tui` and `cli` call only
the services. `internal/app` wires them together.

**Charm v2 (`charm.land/...`).** It is the current stable line. Starting on v1
would mean a migration later.

**One SQLite connection per process.** It removes lock contention between our
own goroutines. WAL, the busy timeout and `BEGIN IMMEDIATE` cover other
processes, such as the CLI used while the TUI is open.

**A small migration runner using `PRAGMA user_version`.** The version commits in
the same transaction as the change it describes. It is re-read under the write
lock, so two processes may start at once. A database from a newer version is
refused, not modified.

**Projects are archived, not deleted.** Tasks and notes `RESTRICT` the deletion
of their project, so content cannot disappear by cascade. Subtasks do cascade
with their parent, and links to a deleted note become unresolved.

**Instants and dates are different types.** Instants are UTC text of fixed
width, which sorts correctly. Start and due dates are plain calendar days, so
changing time zone never moves a deadline.

**Slugs are made unique by the index.** Creation tries `name`, `name-2`, and so
on until the insert succeeds, so there is no gap between checking and writing.

**Search has its own integer-keyed document table.** An FTS5 index cannot safely
use the implicit rowids of UUID-keyed tables, because `VACUUM` may renumber them.
Triggers keep the index current, so no code path can forget to.

**The interface works on a snapshot.** Everything except note text is loaded at
once and reloaded after each change. That is fast at thousands of items and
keeps every screen consistent. Sequence numbers discard outdated answers.

**Screens are functions from data to lines.** The root model owns all state and
changes it only in `Update`. A page is cached until something it shows changes,
and rows are painted only when visible.

**Notes carry a revision.** Saving names the revision that was edited. If the
stored one is newer, the text goes into a new note: a duplicate is easier to fix
than a lost paragraph.

**A document outlives its screen until it is saved.** Navigation never waits for
the disk, and a failed save never discards the buffer.

**Our own editor component.** The stock text area has no selection, undo,
highlighting or completion. It sits behind the `editor.Editor` interface.

**A daily note shows its day's tasks; it does not contain them.** They are the
same records as everywhere else, so there is nothing to keep in sync.

**Short ids are the end of the UUID.** UUIDv7 starts with a timestamp, so items
created together share a beginning.

**Rendered Markdown is filtered.** Entities can spell control characters that
raw text is not allowed to contain, and the terminal would obey them.
