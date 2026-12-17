// Package dates is the Oberstufe's dates and times (the Kalender, src/core/dates/): per child and task kind `<lang>:<kind>`,
// his first answers of the last 10 (newest last) (dates.py). The tasks themselves are made by rules on the page; the server
// keeps the record.
package dates

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/frankandreas/brightville/backend-go/internal/clock"
	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/db/q"
	"github.com/frankandreas/brightville/backend-go/internal/keys"
	"github.com/frankandreas/brightville/backend-go/internal/pyjson"
	"github.com/frankandreas/brightville/backend-go/internal/vocab"
)

// Recent is how many of his answers per kind are kept.
const Recent = 10

// DatesRecord is what is kept of one kind of task. The JSON is what the page reads. (The type names of the lessons are all
// different: Huma's registry holds each name once.)
type DatesRecord struct {
	Recent []bool `json:"recent"`
}

// DatesState is his record per task kind, and (not for the parents) the keys of his latest results the server has.
type DatesState struct {
	Progress map[string]DatesRecord `json:"progress"`
	Seen     *[]string              `json:"seen,omitempty"`
}

// Answer is one task asked.
type Answer struct {
	Kind  string
	Right bool
}

// Dates is the lesson of the database.
type Dates struct{ DB *sql.DB }

// State is his record per task kind, and (with seen) the keys of his latest results the server has.
func (d *Dates) State(ctx context.Context, personID int64, seen bool) (DatesState, error) {
	qs := q.New(d.DB)
	state := DatesState{Progress: map[string]DatesRecord{}}
	rows, err := qs.DatesProgress(ctx, personID)
	if err != nil {
		return state, err
	}
	for _, r := range rows {
		record := DatesRecord{Recent: []bool{}}
		if err := json.Unmarshal([]byte(r.Recent), &record.Recent); err != nil {
			return state, err
		}
		state.Progress[r.Kind] = record
	}
	if seen {
		latest, err := qs.DatesSeen(ctx, q.DatesSeenParams{PersonID: personID, Limit: keys.Seen})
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

// Record is one round's first answers, counted once (by its key); a kind of the other language, or not `<lang>:<kind>`, is
// skipped.
func (d *Dates) Record(ctx context.Context, personID int64, key, lang string, answers []Answer) error {
	today := clock.Today()
	return db.InTx(ctx, d.DB, func(tx *q.Queries) error {
		if err := tx.DatesForgetKeys(ctx, q.DatesForgetKeysParams{PersonID: personID, Day: keys.ForgetBefore(today)}); err != nil {
			return err
		}
		inserted, err := tx.DatesTakeKey(ctx, q.DatesTakeKeyParams{PersonID: personID, Key: key, Day: today})
		if err != nil || inserted != 1 {
			return err
		}
		for _, answer := range answers {
			parts := strings.Split(answer.Kind, ":")
			if !vocab.IsLang(lang) || len(parts) != 2 || parts[0] != lang || parts[1] == "" {
				continue
			}
			recent := []bool{}
			stored, err := tx.DatesKind(ctx, q.DatesKindParams{PersonID: personID, Kind: answer.Kind})
			if err == nil {
				err = json.Unmarshal([]byte(stored), &recent)
			}
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			recent = append(recent, answer.Right)
			if len(recent) > Recent {
				recent = recent[len(recent)-Recent:]
			}
			if err := tx.DatesStore(ctx, q.DatesStoreParams{
				PersonID: personID, Kind: answer.Kind, Recent: pyjson.DumpsBools(recent),
			}); err != nil {
				return err
			}
		}
		return nil
	})
}
