-- Bumped only when a note's content changes, so an editor can tell whether the
-- text it loaded is still current.
ALTER TABLE notes ADD COLUMN revision INTEGER NOT NULL DEFAULT 1;

CREATE TABLE attachments (
    id         TEXT PRIMARY KEY NOT NULL,
    note_id    TEXT NOT NULL REFERENCES notes (id) ON DELETE CASCADE,
    name       TEXT NOT NULL CHECK (name <> ''),
    size       INTEGER NOT NULL,
    data       BLOB NOT NULL,
    created_at TEXT NOT NULL
);
CREATE INDEX idx_attachments_note ON attachments (note_id);

-- Recently used searches and palette commands.
CREATE TABLE recents (
    kind    TEXT NOT NULL CHECK (kind IN ('search', 'command')),
    value   TEXT NOT NULL CHECK (value <> ''),
    used_at TEXT NOT NULL,
    PRIMARY KEY (kind, value)
) WITHOUT ROWID;

-- A task's section and milestone must belong to the task's own project.
CREATE TRIGGER tasks_scope_insert BEFORE INSERT ON tasks
WHEN (NEW.section_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM sections WHERE id = NEW.section_id AND project_id = NEW.project_id))
  OR (NEW.milestone_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM milestones WHERE id = NEW.milestone_id AND project_id = NEW.project_id))
BEGIN SELECT RAISE(ABORT, 'section or milestone belongs to another project'); END;
CREATE TRIGGER tasks_scope_update BEFORE UPDATE OF project_id, section_id, milestone_id ON tasks
WHEN (NEW.section_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM sections WHERE id = NEW.section_id AND project_id = NEW.project_id))
  OR (NEW.milestone_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM milestones WHERE id = NEW.milestone_id AND project_id = NEW.project_id))
BEGIN SELECT RAISE(ABORT, 'section or milestone belongs to another project'); END;

-- Full-text search. search_documents gives every entity a stable integer key:
-- the implicit rowids of tables with text keys may change on VACUUM.
CREATE TABLE search_documents (
    id        INTEGER PRIMARY KEY,
    kind      TEXT NOT NULL,
    entity_id TEXT NOT NULL UNIQUE
);
CREATE VIRTUAL TABLE search_index USING fts5(title, body, tokenize = 'unicode61 remove_diacritics 2', prefix = '2 3');

CREATE TRIGGER search_documents_delete AFTER DELETE ON search_documents
BEGIN DELETE FROM search_index WHERE rowid = OLD.id; END;

CREATE TRIGGER projects_search_insert AFTER INSERT ON projects BEGIN
    INSERT INTO search_documents (kind, entity_id) VALUES ('project', NEW.id);
    INSERT INTO search_index (rowid, title, body) SELECT id, NEW.name, NEW.description FROM search_documents WHERE entity_id = NEW.id;
END;
CREATE TRIGGER projects_search_update AFTER UPDATE OF name, description ON projects BEGIN
    UPDATE search_index SET title = NEW.name, body = NEW.description WHERE rowid = (SELECT id FROM search_documents WHERE entity_id = NEW.id);
END;
CREATE TRIGGER projects_search_delete AFTER DELETE ON projects
BEGIN DELETE FROM search_documents WHERE entity_id = OLD.id; END;

CREATE TRIGGER tasks_search_insert AFTER INSERT ON tasks BEGIN
    INSERT INTO search_documents (kind, entity_id) VALUES ('task', NEW.id);
    INSERT INTO search_index (rowid, title, body) SELECT id, NEW.title, NEW.description FROM search_documents WHERE entity_id = NEW.id;
END;
CREATE TRIGGER tasks_search_update AFTER UPDATE OF title, description ON tasks BEGIN
    UPDATE search_index SET title = NEW.title, body = NEW.description WHERE rowid = (SELECT id FROM search_documents WHERE entity_id = NEW.id);
END;
CREATE TRIGGER tasks_search_delete AFTER DELETE ON tasks
BEGIN DELETE FROM search_documents WHERE entity_id = OLD.id; END;

CREATE TRIGGER notes_search_insert AFTER INSERT ON notes BEGIN
    INSERT INTO search_documents (kind, entity_id) VALUES ('note', NEW.id);
    INSERT INTO search_index (rowid, title, body) SELECT id, NEW.title, NEW.content FROM search_documents WHERE entity_id = NEW.id;
END;
CREATE TRIGGER notes_search_update AFTER UPDATE OF title, content ON notes BEGIN
    UPDATE search_index SET title = NEW.title, body = NEW.content WHERE rowid = (SELECT id FROM search_documents WHERE entity_id = NEW.id);
END;
CREATE TRIGGER notes_search_delete AFTER DELETE ON notes
BEGIN DELETE FROM search_documents WHERE entity_id = OLD.id; END;

CREATE TRIGGER tags_search_insert AFTER INSERT ON tags BEGIN
    INSERT INTO search_documents (kind, entity_id) VALUES ('tag', NEW.id);
    INSERT INTO search_index (rowid, title, body) SELECT id, NEW.name, '' FROM search_documents WHERE entity_id = NEW.id;
END;
CREATE TRIGGER tags_search_update AFTER UPDATE OF name ON tags BEGIN
    UPDATE search_index SET title = NEW.name WHERE rowid = (SELECT id FROM search_documents WHERE entity_id = NEW.id);
END;
CREATE TRIGGER tags_search_delete AFTER DELETE ON tags
BEGIN DELETE FROM search_documents WHERE entity_id = OLD.id; END;

-- Index what an earlier version already stored.
INSERT INTO search_documents (kind, entity_id) SELECT 'project', id FROM projects;
INSERT INTO search_documents (kind, entity_id) SELECT 'task', id FROM tasks;
INSERT INTO search_documents (kind, entity_id) SELECT 'note', id FROM notes;
INSERT INTO search_documents (kind, entity_id) SELECT 'tag', id FROM tags;
INSERT INTO search_index (rowid, title, body) SELECT d.id, p.name, p.description FROM search_documents d JOIN projects p ON p.id = d.entity_id;
INSERT INTO search_index (rowid, title, body) SELECT d.id, t.title, t.description FROM search_documents d JOIN tasks t ON t.id = d.entity_id;
INSERT INTO search_index (rowid, title, body) SELECT d.id, n.title, n.content FROM search_documents d JOIN notes n ON n.id = d.entity_id;
INSERT INTO search_index (rowid, title, body) SELECT d.id, g.name, '' FROM search_documents d JOIN tags g ON g.id = d.entity_id;
