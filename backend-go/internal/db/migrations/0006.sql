
INSERT OR IGNORE INTO goal_days (person_id, day, goal)
SELECT e.person_id, substr(e.at, 1, 10), COALESCE(p.daily_goal, 2)
FROM events e LEFT JOIN players p ON p.person_id = e.person_id
WHERE e.kind = 'visit'
GROUP BY e.person_id, substr(e.at, 1, 10)
HAVING COUNT(*) >= COALESCE(p.daily_goal, 2);
