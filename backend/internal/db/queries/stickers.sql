-- name: StickerIDs :many
SELECT sticker_id FROM stickers WHERE person_id = ?;

-- name: InsertSticker :execrows
INSERT OR IGNORE INTO stickers (person_id, sticker_id, earned_at) VALUES (?, ?, ?);

-- name: ListStickers :many
SELECT sticker_id, earned_at, seen FROM stickers WHERE person_id = ? ORDER BY earned_at, rowid;

-- name: MarkSeen :exec
UPDATE stickers SET seen = 1 WHERE person_id = ? AND sticker_id = ?;
