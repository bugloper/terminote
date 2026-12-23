-- name: CreateFirstWorkspace :exec
-- A single statement, so two processes starting at once cannot both insert.
INSERT INTO workspaces (id, name, created_at, updated_at)
SELECT sqlc.arg(id), sqlc.arg(name), sqlc.arg(created_at), sqlc.arg(updated_at)
WHERE NOT EXISTS (SELECT 1 FROM workspaces);

-- name: GetFirstWorkspace :one
SELECT * FROM workspaces ORDER BY id LIMIT 1;
