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

**Screens are pure functions from data to lines.** The root model owns all state
and changes it only in `Update`. The editor in M3 will be a stateful component.
