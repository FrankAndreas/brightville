-- name: PlayerRow :one
SELECT stars, day, visits, play_seconds, daily_goal, play_minutes, savings, level FROM players WHERE person_id = ?;

-- name: UpsertPlayer :exec
INSERT INTO players (person_id, stars, day, visits, play_seconds, daily_goal, play_minutes, savings, level)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (person_id) DO UPDATE SET stars = excluded.stars, day = excluded.day, visits = excluded.visits,
    play_seconds = excluded.play_seconds, daily_goal = excluded.daily_goal, play_minutes = excluded.play_minutes,
    savings = excluded.savings, level = excluded.level;
