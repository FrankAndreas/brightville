-- name: OwnedFurniture :many
SELECT item_id, got_at FROM furniture WHERE person_id = ? ORDER BY got_at, rowid;

-- name: InsertFurniture :exec
INSERT INTO furniture (person_id, item_id, got_at) VALUES (?, ?, ?);

-- name: RoomPlaced :one
SELECT placed FROM rooms WHERE person_id = ?;

-- name: UpsertRoom :exec
INSERT INTO rooms (person_id, placed) VALUES (?, ?)
ON CONFLICT (person_id) DO UPDATE SET placed = excluded.placed;
