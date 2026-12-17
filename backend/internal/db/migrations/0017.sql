
CREATE TABLE dates_progress (
    person_id INTEGER NOT NULL,
    kind TEXT NOT NULL,
    recent TEXT NOT NULL,
    PRIMARY KEY (person_id, kind)
);
CREATE TABLE dates_keys (
    person_id INTEGER NOT NULL,
    key TEXT NOT NULL,
    day TEXT NOT NULL,
    PRIMARY KEY (person_id, key)
);
