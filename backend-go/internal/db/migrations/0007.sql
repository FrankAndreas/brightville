
ALTER TABLE players ADD COLUMN savings INTEGER NOT NULL DEFAULT 0;
UPDATE players SET savings = stars;
CREATE TABLE looks (
    person_id INTEGER PRIMARY KEY,
    look TEXT NOT NULL,
    worn TEXT NOT NULL DEFAULT '{}'
);
CREATE TABLE outfits (
    person_id INTEGER NOT NULL,
    item_id TEXT NOT NULL,
    how TEXT NOT NULL,
    got_at TEXT NOT NULL,
    PRIMARY KEY (person_id, item_id)
);
