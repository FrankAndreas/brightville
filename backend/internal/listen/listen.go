// Package listen is the Oberstufe's listening scenes (shared/listen/<lang>.json): per child and scene key
// `<lang>:<topic>:<id>`, how often he answered it right, the last day right (or none) and the last day asked
// (listen.py). The page picks the scenes of a round from this (src/core/listen/round.ts); the server only keeps the record.
package listen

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

// ListenRecord is what is kept of one scene. The JSON is what the page reads. (The type names of the lessons are all
// different: Huma's registry holds each name once.)
type ListenRecord struct {
	Right     int64   `json:"right"`
	LastRight *string `json:"last_right"`
	LastAsked string  `json:"last_asked"`
}

// ListenState is his record per scene, and (not for the parents) the keys of his latest results the server has.
type ListenState struct {
	Progress map[string]ListenRecord `json:"progress"`
	Seen     *[]string               `json:"seen,omitempty"`
}

// Answer is one scene asked.
type Answer struct {
	Scene string
	Right bool
}

// Listen is the lesson of the database.
type Listen struct{ DB *sql.DB }

// State is his record per scene, and (with seen) the keys of his latest results the server has.
func (l *Listen) State(ctx context.Context, personID int64, seen bool) (ListenState, error) {
	qs := q.New(l.DB)
	state := ListenState{Progress: map[string]ListenRecord{}}
	rows, err := qs.ListenProgress(ctx, personID)
	if err != nil {
		return state, err
	}
	for _, r := range rows {
		record := ListenRecord{Right: r.RightCount, LastAsked: r.LastAsked}
		if r.LastRight.Valid {
			record.LastRight = &r.LastRight.String
		}
		state.Progress[r.Scene] = record
	}
	if seen {
		latest, err := qs.ListenSeen(ctx, q.ListenSeenParams{PersonID: personID, Limit: keys.Seen})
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

// Record is one round's answers, counted once (by its key); a scene of the other language is skipped.
func (l *Listen) Record(ctx context.Context, personID int64, key, lang string, answers []Answer) error {
	today := clock.Today()
	return db.InTx(ctx, l.DB, func(tx *q.Queries) error {
		if err := tx.ListenForgetKeys(ctx, q.ListenForgetKeysParams{PersonID: personID, Day: keys.ForgetBefore(today)}); err != nil {
			return err
		}
		inserted, err := tx.ListenTakeKey(ctx, q.ListenTakeKeyParams{PersonID: personID, Key: key, Day: today})
		if err != nil || inserted != 1 {
			return err
		}
		for _, answer := range answers {
			if !vocab.IsLang(lang) || !strings.HasPrefix(answer.Scene, lang+":") {
				continue
			}
			right, lastRight := int64(0), sql.NullString{}
			if answer.Right {
				right, lastRight = 1, sql.NullString{String: today, Valid: true}
			}
			if err := tx.ListenStore(ctx, q.ListenStoreParams{
				PersonID: personID, Scene: answer.Scene, RightCount: right, LastRight: lastRight, LastAsked: today,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}
