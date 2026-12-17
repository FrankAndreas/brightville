// Package reading is the Oberstufe's reading room (shared/reading/<lang>.json): per child and text `<lang>:<topic>:<id>`,
// how often he read it, the last day he read it and how many of its four questions he got right that time (reading.py). The
// page picks the next text from this (src/core/reading/rules.ts); the server keeps the record.
package reading

import (
	"context"
	"database/sql"
	"strings"

	"github.com/frankandreas/brightville/backend-go/internal/clock"
	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/db/q"
	"github.com/frankandreas/brightville/backend-go/internal/keys"
	"github.com/frankandreas/brightville/backend-go/internal/vocab"
)

// ReadingRecord is what is kept of one text. The JSON is what the page reads. (The type names of the lessons are all
// different: Huma's registry holds each name once.)
type ReadingRecord struct {
	Reads     int64  `json:"reads"`
	LastRead  string `json:"last_read"`
	LastRight int64  `json:"last_right"`
}

// ReadingState is his record per text, and (not for the parents) the keys of his latest visits the server has.
type ReadingState struct {
	Progress map[string]ReadingRecord `json:"progress"`
	Seen     *[]string                `json:"seen,omitempty"`
}

// Answer is one text read, with how many of its questions he got right.
type Answer struct {
	Text  string
	Right int64
}

// Reading is the lesson of the database.
type Reading struct{ DB *sql.DB }

// State is his record per text, and (with seen) the keys of his latest visits the server has.
func (r *Reading) State(ctx context.Context, personID int64, seen bool) (ReadingState, error) {
	qs := q.New(r.DB)
	state := ReadingState{Progress: map[string]ReadingRecord{}}
	rows, err := qs.ReadingProgress(ctx, personID)
	if err != nil {
		return state, err
	}
	for _, row := range rows {
		state.Progress[row.Text] = ReadingRecord{Reads: row.Reads, LastRead: row.LastRead, LastRight: row.LastRight}
	}
	if seen {
		latest, err := qs.ReadingSeen(ctx, q.ReadingSeenParams{PersonID: personID, Limit: keys.Seen})
		if err != nil {
			return state, err
		}
		if latest == nil {
			latest = []string{}
		}
		state.Seen = &latest
	}
	return state, nil
}

// Record is one visit's texts, counted once (by its key); a text of the other language, or not `<lang>:<topic>:<id>`, is
// skipped.
func (r *Reading) Record(ctx context.Context, personID int64, key, lang string, answers []Answer) error {
	today := clock.Today()
	return db.InTx(ctx, r.DB, func(tx *q.Queries) error {
		if err := tx.ReadingForgetKeys(ctx, q.ReadingForgetKeysParams{PersonID: personID, Day: keys.ForgetBefore(today)}); err != nil {
			return err
		}
		inserted, err := tx.ReadingTakeKey(ctx, q.ReadingTakeKeyParams{PersonID: personID, Key: key, Day: today})
		if err != nil || inserted != 1 {
			return err
		}
		for _, answer := range answers {
			parts := strings.SplitN(answer.Text, ":", 3)
			if !vocab.IsLang(lang) || len(parts) != 3 || parts[0] != lang || parts[1] == "" || parts[2] == "" {
				continue
			}
			if err := tx.ReadingStore(ctx, q.ReadingStoreParams{
				PersonID: personID, Text: answer.Text, LastRead: today, LastRight: answer.Right,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}
