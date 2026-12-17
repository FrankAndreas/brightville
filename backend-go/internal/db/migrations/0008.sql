
CREATE TABLE furniture (
    person_id INTEGER NOT NULL,
    item_id TEXT NOT NULL,
    got_at TEXT NOT NULL,
    PRIMARY KEY (person_id, item_id)
);
CREATE TABLE rooms (
    person_id INTEGER PRIMARY KEY,
    placed TEXT NOT NULL DEFAULT '{}'
);
