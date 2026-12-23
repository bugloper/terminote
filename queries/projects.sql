-- name: CreateProject :exec
INSERT INTO projects (
    id, workspace_id, name, slug, description, color, status, priority,
    start_date, due_date, created_at, updated_at, archived_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetProject :one
SELECT * FROM projects WHERE id = ?;

-- name: ListProjects :many
SELECT * FROM projects WHERE workspace_id = ? ORDER BY name COLLATE NOCASE, id;

-- name: UpdateProject :exec
UPDATE projects SET name = ?, slug = ?, description = ?, color = ?, status = ?, priority = ?,
    start_date = ?, due_date = ?, updated_at = ?, archived_at = ?
WHERE id = ?;

-- name: CreateSection :exec
INSERT INTO sections (id, project_id, name, position, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?);

-- name: ListSections :many
SELECT s.* FROM sections s JOIN projects p ON p.id = s.project_id
WHERE p.workspace_id = ? ORDER BY s.position, s.id;

-- name: ListProjectSections :many
SELECT * FROM sections WHERE project_id = ? ORDER BY position, id;

-- name: GetSection :one
SELECT * FROM sections WHERE id = ?;

-- name: UpdateSection :exec
UPDATE sections SET name = ?, position = ?, updated_at = ? WHERE id = ?;

-- name: DeleteSection :execrows
DELETE FROM sections WHERE id = ?;

-- name: CreateMilestone :exec
INSERT INTO milestones (id, project_id, name, description, due_date, position, completed_at, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListMilestones :many
SELECT m.* FROM milestones m JOIN projects p ON p.id = m.project_id
WHERE p.workspace_id = ? ORDER BY m.due_date IS NULL, m.due_date, m.id;

-- name: GetMilestone :one
SELECT * FROM milestones WHERE id = ?;

-- name: UpdateMilestone :exec
UPDATE milestones SET name = ?, description = ?, due_date = ?, completed_at = ?, updated_at = ? WHERE id = ?;

-- name: DeleteMilestone :execrows
DELETE FROM milestones WHERE id = ?;
