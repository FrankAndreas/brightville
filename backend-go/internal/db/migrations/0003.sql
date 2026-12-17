
CREATE TABLE paintings (
    person_id INTEGER NOT NULL,
    id TEXT NOT NULL,
    image BLOB NOT NULL,
    image_type TEXT NOT NULL,
    thumb BLOB NOT NULL,
    thumb_type TEXT NOT NULL,
    updated INTEGER NOT NULL,
    PRIMARY KEY (person_id, id)
);
