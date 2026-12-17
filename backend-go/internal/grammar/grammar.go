// Package grammar is the Oberstufe's grammar (shared/grammar/<lang>.json): per child and topic `<lang>:<topic>`, his first
// answers of the last 20 items (newest last) and the items he missed last time (so they come back first). An item's key is
// `<lang>:<topic>:<id>` (grammar.py). The page picks the items of a round from this (src/core/grammar/round.ts); the server
// keeps the record.
package grammar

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

const (
	Recent = 20
	Missed = 20
)

// GrammarRecord is what is kept of one topic. The JSON is what the page reads. (The type names of the lessons are all
// different: Huma's registry holds each name once.)
type GrammarRecord struct {
	Recent []bool   `json:"recent"`
	Missed []string `json:"missed"`
}

// GrammarState is his record per topic, and (not for the parents) the keys of his latest results the server has.
type GrammarState struct {
	Progress map[string]GrammarRecord `json:"progress"`
	Seen     *[]string                `json:"seen,omitempty"`
}

// Answer is one item asked.
type Answer struct {
	Item  string
	Right bool
}

// Grammar is the lesson of the database.
type Grammar struct{ DB *sql.DB }

func decode(recent, missed string) (GrammarRecord, error) {
	record := GrammarRecord{Recent: []bool{}, Missed: []string{}}
	if err := json.Unmarshal([]byte(recent), &record.Recent); err != nil {
		return record, err
	}
	err := json.Unmarshal([]byte(missed), &record.Missed)
	return record, err
}

// State is his record per topic, and (with seen) the keys of his latest results the server has.
func (g *Grammar) State(ctx context.Context, personID int64, seen bool) (GrammarState, error) {
	qs := q.New(g.DB)
	state := GrammarState{Progress: map[string]GrammarRecord{}}
	rows, err := qs.GrammarProgress(ctx, personID)
	if err != nil {
		return state, err
	}
	for _, r := range rows {
		if state.Progress[r.Topic], err = decode(r.Recent, r.Missed); err != nil {
			return state, err
		}
	}
	if seen {
		latest, err := qs.GrammarSeen(ctx, q.GrammarSeenParams{PersonID: personID, Limit: keys.Seen})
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

// Record is one round's first answers, counted once (by its key); an item of the other language, or not shaped
// `<lang>:<topic>:<id>`, is skipped.
func (g *Grammar) Record(ctx context.Context, personID int64, key, lang string, answers []Answer) error {
	today := clock.Today()
	return db.InTx(ctx, g.DB, func(tx *q.Queries) error {
		if err := tx.GrammarForgetKeys(ctx, q.GrammarForgetKeysParams{PersonID: personID, Day: keys.ForgetBefore(today)}); err != nil {
			return err
		}
		inserted, err := tx.GrammarTakeKey(ctx, q.GrammarTakeKeyParams{PersonID: personID, Key: key, Day: today})
		if err != nil || inserted != 1 {
			return err
		}
		for _, answer := range answers {
			parts := strings.SplitN(answer.Item, ":", 3)
			if !vocab.IsLang(lang) || len(parts) != 3 || parts[0] != lang || parts[1] == "" || parts[2] == "" {
				continue
			}
			topic := parts[0] + ":" + parts[1]
			record := GrammarRecord{Recent: []bool{}, Missed: []string{}}
			row, err := tx.GrammarTopic(ctx, q.GrammarTopicParams{PersonID: personID, Topic: topic})
			if err == nil {
				record, err = decode(row.Recent, row.Missed)
			}
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			recent := append(record.Recent, answer.Right)
			if len(recent) > Recent {
				recent = recent[len(recent)-Recent:]
			}
			missed := []string{}
			for _, m := range record.Missed {
				if m != answer.Item {
					missed = append(missed, m)
				}
			}
			if !answer.Right {
				missed = append(missed, answer.Item)
				if len(missed) > Missed {
					missed = missed[len(missed)-Missed:]
				}
			}
			if err := tx.GrammarStore(ctx, q.GrammarStoreParams{
				PersonID: personID, Topic: topic, Recent: pyjson.DumpsBools(recent), Missed: pyjson.DumpsStrings(missed),
			}); err != nil {
				return err
			}
		}
		return nil
	})
}
