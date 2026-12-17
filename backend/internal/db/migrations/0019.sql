
CREATE TABLE speak_progress (
    person_id INTEGER NOT NULL,
    item TEXT NOT NULL,
    right_count INTEGER NOT NULL,
    last_right TEXT,
    last_asked TEXT NOT NULL,
    PRIMARY KEY (person_id, item)
);
CREATE TABLE speak_keys (
    person_id INTEGER NOT NULL,
    key TEXT NOT NULL,
    day TEXT NOT NULL,
    PRIMARY KEY (person_id, key)
);
