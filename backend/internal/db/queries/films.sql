-- name: FilmList :many
SELECT id, youtube_id, title, level FROM films ORDER BY id;

-- name: FilmIsListed :one
SELECT EXISTS (SELECT 1 FROM films WHERE youtube_id = ? AND level = ?);

-- name: FilmCount :one
SELECT COUNT(*) FROM films WHERE level = ?;

-- name: InsertFilm :execlastid
INSERT INTO films (youtube_id, title, level) VALUES (?, ?, ?);

-- name: DeleteFilm :execrows
DELETE FROM films WHERE id = ?;
