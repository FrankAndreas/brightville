-- name: PersonRow :one
SELECT name, role, color, active FROM people WHERE id = ?;

-- name: UpsertPerson :exec
INSERT INTO people (id, name, role, color, active) VALUES (?, ?, ?, ?, 1)
ON CONFLICT (id) DO UPDATE SET name = excluded.name, role = excluded.role, color = excluded.color, active = 1;

-- name: HideEveryone :exec
UPDATE people SET active = 0;

-- name: PersonIsActive :one
SELECT EXISTS (SELECT 1 FROM people WHERE id = ? AND active = 1);

-- name: ActivePeople :many
SELECT id, name, role, color FROM people WHERE active = 1 ORDER BY role = 'PARENT', name COLLATE NOCASE;
