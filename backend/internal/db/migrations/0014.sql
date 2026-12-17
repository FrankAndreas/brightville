
CREATE TABLE listen_progress (
    person_id INTEGER NOT NULL,
    scene TEXT NOT NULL,
    right_count INTEGER NOT NULL,
    last_right TEXT,
    last_asked TEXT NOT NULL,
    PRIMARY KEY (person_id, scene)
);
CREATE TABLE listen_keys (
    person_id INTEGER NOT NULL,
    key TEXT NOT NULL,
    day TEXT NOT NULL,
    PRIMARY KEY (person_id, key)
);
