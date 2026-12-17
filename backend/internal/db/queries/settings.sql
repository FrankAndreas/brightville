-- name: NoteModeIfNew :exec
INSERT OR IGNORE INTO settings (key, value) VALUES ('mode', ?);

-- name: Mode :one
SELECT value FROM settings WHERE key = 'mode';
