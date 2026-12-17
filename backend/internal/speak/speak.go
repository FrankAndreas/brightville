// Package speak is the Oberstufe's speaking (the Trommelhaus): per child and item key
// `<lang>:speak:...`, how often he answered it right, the last day right (or none) and the last day asked
// (speak.py). The page picks the items of a round from this; the server only keeps the record.
package speak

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

// SpeakRecord is what is kept of one item. The JSON is what the page reads. (The type names of the lessons are all
// different: Huma's registry holds each name once.)
type SpeakRecord struct {
	Right     int64   `json:"right"`
	LastRight *string `json:"last_right"`
	LastAsked string  `json:"last_asked"`
}

// SpeakState is his record per item, and (not for the parents) the keys of his latest results the server has.
type SpeakState struct {
	Progress map[string]SpeakRecord `json:"progress"`
	Seen     *[]string              `json:"seen,omitempty"`
}

// Answer is one item asked.
type Answer struct {
	Item  string
	Right bool
}

// Speak is the lesson of the database.
type Speak struct{ DB *sql.DB }

// State is his record per item, and (with seen) the keys of his latest results the server has.
func (l *Speak) State(ctx context.Context, personID int64, seen bool) (SpeakState, error) {
	qs := q.New(l.DB)
	state := SpeakState{Progress: map[string]SpeakRecord{}}
	rows, err := qs.SpeakProgress(ctx, personID)
	if err != nil {
		return state, err
	}
	for _, r := range rows {
		record := SpeakRecord{Right: r.RightCount, LastAsked: r.LastAsked}
		if r.LastRight.Valid {
			record.LastRight = &r.LastRight.String
		}
		state.Progress[r.Item] = record
	}
	if seen {
		latest, err := qs.SpeakSeen(ctx, q.SpeakSeenParams{PersonID: personID, Limit: keys.Seen})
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

// Record is one round's answers, counted once (by its key); a item of the other language is skipped.
func (l *Speak) Record(ctx context.Context, personID int64, key, lang string, answers []Answer) error {
	today := clock.Today()
	return db.InTx(ctx, l.DB, func(tx *q.Queries) error {
		if err := tx.SpeakForgetKeys(ctx, q.SpeakForgetKeysParams{PersonID: personID, Day: keys.ForgetBefore(today)}); err != nil {
			return err
		}
		inserted, err := tx.SpeakTakeKey(ctx, q.SpeakTakeKeyParams{PersonID: personID, Key: key, Day: today})
		if err != nil || inserted != 1 {
			return err
		}
		for _, answer := range answers {
			if !vocab.IsLang(lang) || !strings.HasPrefix(answer.Item, lang+":speak:") {
				continue
			}
			right, lastRight := int64(0), sql.NullString{}
			if answer.Right {
				right, lastRight = 1, sql.NullString{String: today, Valid: true}
			}
			if err := tx.SpeakStore(ctx, q.SpeakStoreParams{
				PersonID: personID, Item: answer.Item, RightCount: right, LastRight: lastRight, LastAsked: today,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}
