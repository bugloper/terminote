-- name: TouchRecent :exec
INSERT INTO recents (kind, value, used_at) VALUES (?, ?, ?)
ON CONFLICT (kind, value) DO UPDATE SET used_at = excluded.used_at;

-- name: TrimRecents :exec
DELETE FROM recents WHERE recents.kind = sqlc.arg(kind) AND recents.value NOT IN (
    SELECT r.value FROM recents r WHERE r.kind = sqlc.arg(kind) ORDER BY r.used_at DESC LIMIT 20
);

-- name: ListRecents :many
SELECT value FROM recents WHERE kind = ? ORDER BY used_at DESC;
