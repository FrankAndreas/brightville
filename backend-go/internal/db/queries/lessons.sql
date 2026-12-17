-- Schreiben

-- name: WritingTexts :many
SELECT text FROM writing_texts WHERE person_id = ? ORDER BY position;

-- name: WritingLetters :many
SELECT glyph, level, streak, practised_at FROM writing_letters WHERE person_id = ? ORDER BY glyph;

-- name: WritingLetter :one
SELECT level, streak FROM writing_letters WHERE person_id = ? AND glyph = ?;

-- name: WritingLetterKnown :one
SELECT EXISTS (SELECT 1 FROM writing_letters WHERE person_id = ? AND glyph = ?);

-- name: WritingWeakLetters :one
SELECT COUNT(*) FROM writing_letters WHERE person_id = ? AND level = ? AND introduced_on < ?;

-- name: WritingMetOn :one
SELECT COUNT(*) FROM writing_letters WHERE person_id = ? AND introduced_on = ?;

-- name: WritingDeleteTexts :exec
DELETE FROM writing_texts WHERE person_id = ?;

-- name: WritingInsertText :exec
INSERT INTO writing_texts (person_id, position, text) VALUES (?, ?, ?);

-- name: WritingInsertLetter :exec
INSERT INTO writing_letters (person_id, glyph, level, streak, introduced_on) VALUES (?, ?, ?, 0, ?);

-- name: WritingUpdateLetter :exec
UPDATE writing_letters SET level = ?, streak = ?, practised_at = ? WHERE person_id = ? AND glyph = ?;

-- name: WritingForgetKeys :exec
DELETE FROM writing_keys WHERE person_id = ? AND day < ?;

-- name: WritingTakeKey :execrows
INSERT OR IGNORE INTO writing_keys (person_id, key, day) VALUES (?, ?, ?);

-- The School's ladders

-- name: SchoolLadder :one
SELECT step, recent FROM school_ladders WHERE person_id = ? AND ladder = ?;

-- name: SchoolStore :exec
INSERT INTO school_ladders (person_id, ladder, step, recent) VALUES (?, ?, ?, ?)
ON CONFLICT (person_id, ladder) DO UPDATE SET step = excluded.step, recent = excluded.recent;

-- name: SchoolSeen :many
SELECT key FROM school_keys WHERE person_id = ? ORDER BY rowid DESC LIMIT ?;

-- name: SchoolForgetKeys :exec
DELETE FROM school_keys WHERE person_id = ? AND day < ?;

-- name: SchoolTakeKey :execrows
INSERT OR IGNORE INTO school_keys (person_id, key, day) VALUES (?, ?, ?);

-- Vocabulary

-- name: VocabListRow :one
SELECT id, lang, name FROM vocab_lists WHERE id = ?;

-- name: VocabListIDs :many
SELECT id FROM vocab_lists WHERE person_id = ? ORDER BY id;

-- name: VocabWords :many
SELECT de, foreign_ FROM vocab_words WHERE list_id = ? ORDER BY position;

-- name: VocabOwner :one
SELECT person_id FROM vocab_lists WHERE id = ?;

-- name: VocabCountLists :one
SELECT COUNT(*) FROM vocab_lists WHERE person_id = ? AND lang = ?;

-- name: VocabInsertList :execlastid
INSERT INTO vocab_lists (person_id, lang, name) VALUES (?, ?, ?);

-- name: VocabUpdateList :exec
UPDATE vocab_lists SET lang = ?, name = ? WHERE id = ?;

-- name: VocabDeleteWords :exec
DELETE FROM vocab_words WHERE list_id = ?;

-- name: VocabInsertWord :exec
INSERT INTO vocab_words (list_id, position, de, foreign_) VALUES (?, ?, ?, ?);

-- name: VocabDeleteList :exec
DELETE FROM vocab_lists WHERE id = ?;

-- name: VocabProgress :many
SELECT word, box, due FROM vocab_progress WHERE person_id = ?;

-- name: VocabBox :one
SELECT box FROM vocab_progress WHERE person_id = ? AND word = ?;

-- name: VocabStore :exec
INSERT INTO vocab_progress (person_id, word, box, due) VALUES (?, ?, ?, ?)
ON CONFLICT (person_id, word) DO UPDATE SET box = excluded.box, due = excluded.due;

-- name: VocabSeen :many
SELECT key FROM vocab_keys WHERE person_id = ? ORDER BY rowid DESC LIMIT ?;

-- name: VocabForgetKeys :exec
DELETE FROM vocab_keys WHERE person_id = ? AND day < ?;

-- name: VocabTakeKey :execrows
INSERT OR IGNORE INTO vocab_keys (person_id, key, day) VALUES (?, ?, ?);

-- Listening scenes

-- name: ListenProgress :many
SELECT scene, right_count, last_right, last_asked FROM listen_progress WHERE person_id = ?;

-- name: ListenStore :exec
INSERT INTO listen_progress (person_id, scene, right_count, last_right, last_asked) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (person_id, scene) DO UPDATE SET
    right_count = right_count + excluded.right_count,
    last_right = COALESCE(excluded.last_right, last_right),
    last_asked = excluded.last_asked;

-- name: ListenSeen :many
SELECT key FROM listen_keys WHERE person_id = ? ORDER BY rowid DESC LIMIT ?;

-- name: ListenForgetKeys :exec
DELETE FROM listen_keys WHERE person_id = ? AND day < ?;

-- name: ListenTakeKey :execrows
INSERT OR IGNORE INTO listen_keys (person_id, key, day) VALUES (?, ?, ?);

-- Speaking

-- name: SpeakProgress :many
SELECT item, right_count, last_right, last_asked FROM speak_progress WHERE person_id = ?;

-- name: SpeakStore :exec
INSERT INTO speak_progress (person_id, item, right_count, last_right, last_asked) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (person_id, item) DO UPDATE SET
    right_count = right_count + excluded.right_count,
    last_right = COALESCE(excluded.last_right, last_right),
    last_asked = excluded.last_asked;

-- name: SpeakSeen :many
SELECT key FROM speak_keys WHERE person_id = ? ORDER BY rowid DESC LIMIT ?;

-- name: SpeakForgetKeys :exec
DELETE FROM speak_keys WHERE person_id = ? AND day < ?;

-- name: SpeakTakeKey :execrows
INSERT OR IGNORE INTO speak_keys (person_id, key, day) VALUES (?, ?, ?);

-- Grammar

-- name: GrammarProgress :many
SELECT topic, recent, missed FROM grammar_progress WHERE person_id = ?;

-- name: GrammarTopic :one
SELECT recent, missed FROM grammar_progress WHERE person_id = ? AND topic = ?;

-- name: GrammarStore :exec
INSERT INTO grammar_progress (person_id, topic, recent, missed) VALUES (?, ?, ?, ?)
ON CONFLICT (person_id, topic) DO UPDATE SET recent = excluded.recent, missed = excluded.missed;

-- name: GrammarSeen :many
SELECT key FROM grammar_keys WHERE person_id = ? ORDER BY rowid DESC LIMIT ?;

-- name: GrammarForgetKeys :exec
DELETE FROM grammar_keys WHERE person_id = ? AND day < ?;

-- name: GrammarTakeKey :execrows
INSERT OR IGNORE INTO grammar_keys (person_id, key, day) VALUES (?, ?, ?);

-- Reading

-- name: ReadingProgress :many
SELECT text, reads, last_read, last_right FROM reading_progress WHERE person_id = ?;

-- name: ReadingStore :exec
INSERT INTO reading_progress (person_id, text, reads, last_read, last_right) VALUES (?, ?, 1, ?, ?)
ON CONFLICT (person_id, text) DO UPDATE SET
    reads = reads + 1, last_read = excluded.last_read, last_right = excluded.last_right;

-- name: ReadingSeen :many
SELECT key FROM reading_keys WHERE person_id = ? ORDER BY rowid DESC LIMIT ?;

-- name: ReadingForgetKeys :exec
DELETE FROM reading_keys WHERE person_id = ? AND day < ?;

-- name: ReadingTakeKey :execrows
INSERT OR IGNORE INTO reading_keys (person_id, key, day) VALUES (?, ?, ?);

-- Dates and times

-- name: DatesProgress :many
SELECT kind, recent FROM dates_progress WHERE person_id = ?;

-- name: DatesKind :one
SELECT recent FROM dates_progress WHERE person_id = ? AND kind = ?;

-- name: DatesStore :exec
INSERT INTO dates_progress (person_id, kind, recent) VALUES (?, ?, ?)
ON CONFLICT (person_id, kind) DO UPDATE SET recent = excluded.recent;

-- name: DatesSeen :many
SELECT key FROM dates_keys WHERE person_id = ? ORDER BY rowid DESC LIMIT ?;

-- name: DatesForgetKeys :exec
DELETE FROM dates_keys WHERE person_id = ? AND day < ?;

-- name: DatesTakeKey :execrows
INSERT OR IGNORE INTO dates_keys (person_id, key, day) VALUES (?, ?, ?);
