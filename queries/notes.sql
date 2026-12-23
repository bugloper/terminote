-- name: CreateNote :exec
INSERT INTO notes (id, workspace_id, project_id, title, content, daily_date, created_at, updated_at, archived_at, revision)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetNote :one
SELECT * FROM notes WHERE id = ?;

-- name: GetDailyNote :one
SELECT * FROM notes WHERE workspace_id = ? AND daily_date = ?;

-- name: ListNoteHeaders :many
SELECT id, workspace_id, project_id, title, daily_date, created_at, updated_at, archived_at, revision
FROM notes WHERE workspace_id = ? ORDER BY updated_at DESC, id DESC;

-- name: ListNotes :many
SELECT * FROM notes WHERE workspace_id = ? ORDER BY id;

-- name: UpdateNote :exec
UPDATE notes SET project_id = ?, title = ?, archived_at = ?, updated_at = ? WHERE id = ?;

-- name: UpdateNoteContent :execrows
UPDATE notes SET content = sqlc.arg(content), updated_at = sqlc.arg(updated_at), revision = revision + 1
WHERE id = sqlc.arg(id) AND revision = sqlc.arg(revision);

-- name: DeleteNote :execrows
DELETE FROM notes WHERE id = ?;

-- name: ListNoteTags :many
SELECT nt.note_id, g.name FROM note_tags nt JOIN tags g ON g.id = nt.tag_id WHERE g.workspace_id = ? ORDER BY g.name;

-- name: TagsOfNote :many
SELECT g.name FROM note_tags nt JOIN tags g ON g.id = nt.tag_id WHERE nt.note_id = ? ORDER BY g.name;

-- name: ClearNoteTags :exec
DELETE FROM note_tags WHERE note_id = ?;

-- name: AddNoteTag :exec
INSERT INTO note_tags (note_id, tag_id) VALUES (?, ?) ON CONFLICT DO NOTHING;

-- name: ClearNoteLinks :exec
DELETE FROM note_links WHERE source_note_id = ?;

-- name: AddNoteLink :exec
INSERT INTO note_links (source_note_id, target_title, target_note_id) VALUES (?, ?, NULL) ON CONFLICT DO NOTHING;

-- name: ResolveNoteLinks :exec
-- Points every link with this title at the oldest note that bears it, if any.
UPDATE note_links SET target_note_id = (
    SELECT n.id FROM notes n WHERE n.title = sqlc.arg(title) COLLATE NOCASE ORDER BY n.id LIMIT 1
) WHERE target_title = sqlc.arg(title);

-- name: ListNoteLinks :many
SELECT l.source_note_id, l.target_title, l.target_note_id FROM note_links l
JOIN notes n ON n.id = l.source_note_id WHERE n.workspace_id = ? ORDER BY l.target_title;

-- name: ListLinkingNotes :many
SELECT n.* FROM notes n JOIN note_links l ON l.source_note_id = n.id WHERE l.target_note_id = ? ORDER BY n.id;

-- name: CreateAttachment :exec
INSERT INTO attachments (id, note_id, name, size, data, created_at) VALUES (?, ?, ?, ?, ?, ?);

-- name: ListAttachmentHeaders :many
SELECT a.id, a.note_id, a.name, a.size, a.created_at FROM attachments a
JOIN notes n ON n.id = a.note_id WHERE n.workspace_id = ? ORDER BY a.id;

-- name: GetAttachment :one
SELECT * FROM attachments WHERE id = ?;

-- name: DeleteAttachment :execrows
DELETE FROM attachments WHERE id = ?;
