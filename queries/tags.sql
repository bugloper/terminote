-- name: CreateTag :exec
INSERT INTO tags (id, workspace_id, name, created_at) VALUES (?, ?, ?, ?) ON CONFLICT (workspace_id, name) DO NOTHING;

-- name: GetTagByName :one
SELECT * FROM tags WHERE workspace_id = ? AND name = ?;

-- name: ListTags :many
SELECT * FROM tags WHERE workspace_id = ? ORDER BY name;

-- name: RenameTag :execrows
UPDATE tags SET name = ? WHERE id = ?;

-- name: DeleteTag :execrows
DELETE FROM tags WHERE id = ?;
