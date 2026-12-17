
CREATE TABLE people (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL,
    role TEXT NOT NULL,
    color TEXT,
    active INTEGER NOT NULL DEFAULT 1
);
CREATE TABLE players (
    person_id INTEGER PRIMARY KEY,
    stars INTEGER NOT NULL DEFAULT 0,
    day TEXT NOT NULL DEFAULT '',
    visits INTEGER NOT NULL DEFAULT 0,
    play_seconds INTEGER NOT NULL DEFAULT 0,
    daily_goal INTEGER NOT NULL DEFAULT 2,
    play_minutes INTEGER
);
CREATE TABLE events (
    person_id INTEGER NOT NULL,
    key TEXT NOT NULL,
    kind TEXT NOT NULL,
    building TEXT NOT NULL,
    stars INTEGER NOT NULL,
    at TEXT NOT NULL,
    PRIMARY KEY (person_id, key)
);
