
CREATE TABLE reading_progress (
    person_id INTEGER NOT NULL,
    text TEXT NOT NULL,
    reads INTEGER NOT NULL,
    last_read TEXT NOT NULL,
    last_right INTEGER NOT NULL,
    PRIMARY KEY (person_id, text)
);
CREATE TABLE reading_keys (
    person_id INTEGER NOT NULL,
    key TEXT NOT NULL,
    day TEXT NOT NULL,
    PRIMARY KEY (person_id, key)
);
