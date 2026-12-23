-- Conventions used by every table:
--   * ids are UUIDv7 text, so they sort by creation time;
--   * *_at columns are UTC instants, 'YYYY-MM-DDTHH:MM:SS.sssZ' (sortable text);
--   * *_date columns are calendar dates with no zone, 'YYYY-MM-DD'.
-- Projects are archived, not deleted: tasks and notes RESTRICT the deletion of
-- the project that holds them, so user content cannot vanish by cascade.

CREATE TABLE workspaces (
    id         TEXT PRIMARY KEY NOT NULL,
    name       TEXT NOT NULL CHECK (name <> ''),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE projects (
    id           TEXT PRIMARY KEY NOT NULL,
    workspace_id TEXT NOT NULL REFERENCES workspaces (id) ON DELETE RESTRICT,
    name         TEXT NOT NULL CHECK (name <> ''),
    slug         TEXT NOT NULL CHECK (slug <> ''),
    description  TEXT NOT NULL DEFAULT '',
    color        TEXT NOT NULL,
    status       TEXT NOT NULL CHECK (status IN ('planning', 'active', 'on_hold', 'completed', 'archived')),
    priority     INTEGER NOT NULL DEFAULT 0 CHECK (priority BETWEEN 0 AND 4),
    start_date   TEXT,
    due_date     TEXT,
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL,
    archived_at  TEXT,
    UNIQUE (workspace_id, slug),
    CHECK ((status = 'archived') = (archived_at IS NOT NULL))
);

CREATE TABLE sections (
    id         TEXT PRIMARY KEY NOT NULL,
    project_id TEXT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    name       TEXT NOT NULL CHECK (name <> ''),
    position   INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX idx_sections_project ON sections (project_id, position);

CREATE TABLE milestones (
    id           TEXT PRIMARY KEY NOT NULL,
    project_id   TEXT NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    name         TEXT NOT NULL CHECK (name <> ''),
    description  TEXT NOT NULL DEFAULT '',
    due_date     TEXT,
    position     INTEGER NOT NULL DEFAULT 0,
    completed_at TEXT,
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
);
CREATE INDEX idx_milestones_project ON milestones (project_id, position);

CREATE TABLE tasks (
    id           TEXT PRIMARY KEY NOT NULL,
    workspace_id TEXT NOT NULL REFERENCES workspaces (id) ON DELETE RESTRICT,
    project_id   TEXT REFERENCES projects (id) ON DELETE RESTRICT,
    section_id   TEXT REFERENCES sections (id) ON DELETE SET NULL,
    milestone_id TEXT REFERENCES milestones (id) ON DELETE SET NULL,
    parent_id    TEXT REFERENCES tasks (id) ON DELETE CASCADE,
    title        TEXT NOT NULL CHECK (title <> ''),
    description  TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL CHECK (status IN ('todo', 'in_progress', 'done', 'cancelled')),
    priority     INTEGER NOT NULL DEFAULT 0 CHECK (priority BETWEEN 0 AND 4),
    start_date   TEXT,
    due_date     TEXT,
    position     INTEGER NOT NULL DEFAULT 0,
    completed_at TEXT,
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL,
    CHECK (parent_id IS NULL OR parent_id <> id),
    CHECK ((status = 'done') = (completed_at IS NOT NULL))
);
CREATE INDEX idx_tasks_project ON tasks (project_id, position);
CREATE INDEX idx_tasks_section ON tasks (section_id);
CREATE INDEX idx_tasks_milestone ON tasks (milestone_id);
CREATE INDEX idx_tasks_parent ON tasks (parent_id, position);
CREATE INDEX idx_tasks_status_due ON tasks (workspace_id, status, due_date);

CREATE TABLE notes (
    id           TEXT PRIMARY KEY NOT NULL,
    workspace_id TEXT NOT NULL REFERENCES workspaces (id) ON DELETE RESTRICT,
    project_id   TEXT REFERENCES projects (id) ON DELETE RESTRICT,
    title        TEXT NOT NULL CHECK (title <> ''),
    content      TEXT NOT NULL DEFAULT '',
    daily_date   TEXT, -- set only on daily notes; at most one per day
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL,
    archived_at  TEXT,
    UNIQUE (workspace_id, daily_date)
);
CREATE INDEX idx_notes_project ON notes (project_id);
CREATE INDEX idx_notes_updated ON notes (workspace_id, updated_at);
CREATE INDEX idx_notes_title ON notes (workspace_id, title COLLATE NOCASE);

CREATE TABLE tags (
    id           TEXT PRIMARY KEY NOT NULL,
    workspace_id TEXT NOT NULL REFERENCES workspaces (id) ON DELETE RESTRICT,
    name         TEXT NOT NULL COLLATE NOCASE CHECK (name <> ''),
    created_at   TEXT NOT NULL,
    UNIQUE (workspace_id, name)
);

CREATE TABLE note_tags (
    note_id TEXT NOT NULL REFERENCES notes (id) ON DELETE CASCADE,
    tag_id  TEXT NOT NULL REFERENCES tags (id) ON DELETE CASCADE,
    PRIMARY KEY (note_id, tag_id)
) WITHOUT ROWID;
CREATE INDEX idx_note_tags_tag ON note_tags (tag_id);

CREATE TABLE task_tags (
    task_id TEXT NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    tag_id  TEXT NOT NULL REFERENCES tags (id) ON DELETE CASCADE,
    PRIMARY KEY (task_id, tag_id)
) WITHOUT ROWID;
CREATE INDEX idx_task_tags_tag ON task_tags (tag_id);

-- One row per distinct [[Target Title]] in a note. target_note_id is NULL while
-- the link is unresolved, and becomes NULL again if the target is deleted.
CREATE TABLE note_links (
    source_note_id TEXT NOT NULL REFERENCES notes (id) ON DELETE CASCADE,
    target_title   TEXT NOT NULL COLLATE NOCASE CHECK (target_title <> ''),
    target_note_id TEXT REFERENCES notes (id) ON DELETE SET NULL,
    PRIMARY KEY (source_note_id, target_title)
) WITHOUT ROWID;
CREATE INDEX idx_note_links_target ON note_links (target_note_id);
CREATE INDEX idx_note_links_title ON note_links (target_title);
