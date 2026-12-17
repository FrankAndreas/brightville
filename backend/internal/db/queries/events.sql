-- name: EventByKey :one
SELECT kind, building, at FROM events WHERE person_id = ? AND key = ?;

-- name: InsertEvent :exec
INSERT INTO events (person_id, key, kind, building, stars, at) VALUES (?, ?, ?, ?, ?, ?);

-- name: LastVisitAt :one
SELECT at FROM events WHERE person_id = ? AND kind = 'visit' ORDER BY at DESC LIMIT 1;

-- name: BoughtToday :one
SELECT EXISTS (SELECT 1 FROM events WHERE person_id = ? AND kind = 'buy' AND substr(at, 1, 10) = ?);

-- name: InsertGoalDay :exec
INSERT OR IGNORE INTO goal_days (person_id, day, goal) VALUES (?, ?, ?);

-- name: GoalDays :many
SELECT day FROM goal_days WHERE person_id = ?;

-- name: VisitsPerBuilding :many
SELECT building, COUNT(*) AS n FROM events WHERE person_id = ? AND kind IN ('visit', 'free') GROUP BY building;

-- name: StarsEarned :one
SELECT CAST(COALESCE(SUM(stars), 0) AS INTEGER) AS stars, COUNT(DISTINCT building) AS different FROM events
WHERE person_id = ? AND kind = 'visit';

-- name: LogbookDays :many
SELECT DISTINCT CAST(substr(at, 1, 10) AS TEXT) AS day FROM events WHERE person_id = ? AND at < ?
ORDER BY day DESC LIMIT ?;

-- name: LogbookEntries :many
SELECT building, kind, stars, at FROM events WHERE person_id = ? AND at >= ? AND at < ? ORDER BY at, rowid;

-- name: PaintingStamps :many
SELECT id, updated FROM paintings WHERE person_id = ? ORDER BY updated;
