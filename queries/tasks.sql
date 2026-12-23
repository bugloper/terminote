-- name: CreateTask :exec
INSERT INTO tasks (
    id, workspace_id, project_id, section_id, milestone_id, parent_id, title, description, status,
    priority, start_date, due_date, position, completed_at, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetTask :one
SELECT * FROM tasks WHERE id = ?;

-- name: ListTasks :many
SELECT * FROM tasks WHERE workspace_id = ? ORDER BY position, id;

-- name: ListSubtasks :many
SELECT * FROM tasks WHERE parent_id = ? ORDER BY position, id;

-- name: ListRootTasks :many
SELECT * FROM tasks WHERE parent_id IS NULL AND project_id IS ? AND section_id IS ? ORDER BY position, id;

-- name: NextTaskPosition :one
SELECT CAST(COALESCE(MAX(position), 0) + 1 AS INTEGER) FROM tasks WHERE workspace_id = ?;

-- name: UpdateTask :exec
UPDATE tasks SET project_id = ?, section_id = ?, milestone_id = ?, parent_id = ?, title = ?, description = ?,
    status = ?, priority = ?, start_date = ?, due_date = ?, position = ?, completed_at = ?, updated_at = ?
WHERE id = ?;

-- name: DeleteTask :execrows
DELETE FROM tasks WHERE id = ?;

-- name: ListTaskTags :many
SELECT tt.task_id, g.name FROM task_tags tt JOIN tags g ON g.id = tt.tag_id WHERE g.workspace_id = ? ORDER BY g.name;

-- name: TagsOfTask :many
SELECT g.name FROM task_tags tt JOIN tags g ON g.id = tt.tag_id WHERE tt.task_id = ? ORDER BY g.name;

-- name: ClearTaskTags :exec
DELETE FROM task_tags WHERE task_id = ?;

-- name: AddTaskTag :exec
INSERT INTO task_tags (task_id, tag_id) VALUES (?, ?) ON CONFLICT DO NOTHING;
