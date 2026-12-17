-- name: PaintingList :many
SELECT id, updated FROM paintings WHERE person_id = ? ORDER BY updated DESC, rowid DESC;

-- name: NewestPainting :one
SELECT CAST(COALESCE(MAX(updated), 0) AS INTEGER) AS newest FROM paintings WHERE person_id = ?;

-- name: UpsertPainting :exec
INSERT INTO paintings (person_id, id, image, image_type, thumb, thumb_type, updated) VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (person_id, id) DO UPDATE SET image = excluded.image, image_type = excluded.image_type,
    thumb = excluded.thumb, thumb_type = excluded.thumb_type, updated = excluded.updated;

-- name: TrimPaintings :exec
DELETE FROM paintings WHERE paintings.person_id = ? AND paintings.id NOT IN
    (SELECT newest.id FROM paintings AS newest WHERE newest.person_id = ? ORDER BY newest.updated DESC LIMIT ?);

-- name: PaintingImage :one
SELECT image, image_type FROM paintings WHERE person_id = ? AND id = ?;

-- name: PaintingThumb :one
SELECT thumb, thumb_type FROM paintings WHERE person_id = ? AND id = ?;

-- name: DeletePainting :execrows
DELETE FROM paintings WHERE person_id = ? AND id = ?;
