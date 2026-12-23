-- name: CreateProject :exec
INSERT INTO projects (
    id, workspace_id, name, slug, description, color, status, priority,
    start_date, due_date, created_at, updated_at, archived_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListProjects :many
SELECT * FROM projects WHERE workspace_id = ? ORDER BY name COLLATE NOCASE, id;
