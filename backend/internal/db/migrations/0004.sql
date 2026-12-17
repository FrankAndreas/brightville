
CREATE TABLE stickers (
    person_id INTEGER NOT NULL,
    sticker_id TEXT NOT NULL,
    earned_at TEXT NOT NULL,
    seen INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (person_id, sticker_id)
);
CREATE TABLE goal_days (
    person_id INTEGER NOT NULL,
    day TEXT NOT NULL,
    goal INTEGER NOT NULL,
    PRIMARY KEY (person_id, day)
);
