
CREATE TABLE grammar_progress (
    person_id INTEGER NOT NULL,
    topic TEXT NOT NULL,
    recent TEXT NOT NULL,
    missed TEXT NOT NULL,
    PRIMARY KEY (person_id, topic)
);
CREATE TABLE grammar_keys (
    person_id INTEGER NOT NULL,
    key TEXT NOT NULL,
    day TEXT NOT NULL,
    PRIMARY KEY (person_id, key)
);
