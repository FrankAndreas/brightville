
CREATE TABLE school_ladders (
    person_id INTEGER NOT NULL,
    ladder TEXT NOT NULL,
    step INTEGER NOT NULL,
    recent TEXT NOT NULL DEFAULT '[]',
    PRIMARY KEY (person_id, ladder)
);
CREATE TABLE school_keys (
    person_id INTEGER NOT NULL,
    key TEXT NOT NULL,
    day TEXT NOT NULL,
    PRIMARY KEY (person_id, key)
);
INSERT INTO school_ladders (person_id, ladder, step, recent)
    SELECT DISTINCT person_id, 'rechnen', 2, '[]' FROM events WHERE building = 'school';
