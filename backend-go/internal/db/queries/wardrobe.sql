-- name: LookRow :one
SELECT look, worn FROM looks WHERE person_id = ?;

-- name: UpsertLook :exec
INSERT INTO looks (person_id, look, worn) VALUES (?, ?, ?)
ON CONFLICT (person_id) DO UPDATE SET look = excluded.look, worn = excluded.worn;

-- name: OwnedOutfits :many
SELECT item_id, how, got_at FROM outfits WHERE person_id = ? ORDER BY got_at, rowid;

-- name: InsertBoughtOutfit :exec
INSERT INTO outfits (person_id, item_id, how, got_at) VALUES (?, ?, 'bought', ?);

-- name: InsertGiftOutfit :exec
INSERT OR IGNORE INTO outfits (person_id, item_id, how, got_at) VALUES (?, ?, 'gift', ?);
