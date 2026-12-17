// Package vocab is the Oberstufe's vocabulary trainer: his own lists per language (English, French), and how well he knows
// each word (a box from 0, new, to 5, and the day it is due again) (vocab.py). A word's key is `<lang>:<topic>:<id>` for a
// built-in one (shared/vocab/<lang>.json), also for a word of his that is built in too, and
// `<lang>:own:<its first foreign answer>|<its German>` for any other word of his. The page keeps the same rules
// (src/core/vocab/boxes.ts) to go on while the server is away; the server is the truth.
package vocab

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/frankandreas/brightville/backend-go/internal/clock"
	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/db/q"
	"github.com/frankandreas/brightville/backend-go/internal/game"
	"github.com/frankandreas/brightville/backend-go/internal/keys"
	"github.com/frankandreas/brightville/backend-go/internal/pytext"
	"github.com/frankandreas/brightville/backend-go/internal/shared"
)

const (
	MaxLists = 30
	MaxWords = 60
	MaxSide  = 60
	MaxName  = 40
)

// IsLang tells whether a language is one the lessons keep (English, French).
func IsLang(lang string) bool { return lang == "en" || lang == "fr" }

// VocabWord is a word of his list: German and the foreign one. The JSON is what the page reads. (The type names of the lessons
// are all different: Huma's registry holds each name once.)
type VocabWord struct {
	De      string `json:"de"`
	Foreign string `json:"foreign"`
}

// VocabList is one of his lists.
type VocabList struct {
	ID    int64       `json:"id"`
	Lang  string      `json:"lang"`
	Name  string      `json:"name"`
	Words []VocabWord `json:"words"`
}

// VocabBox is how well he knows a word: its box and the day it is due again.
type VocabBox struct {
	Box int64  `json:"box"`
	Due string `json:"due"`
}

// VocabState is his lists (in the order made), how well he knows each word, and the keys of his latest results the server
// has (not for the parents).
type VocabState struct {
	Lists    []VocabList         `json:"lists"`
	Progress map[string]VocabBox `json:"progress"`
	Seen     *[]string           `json:"seen,omitempty"`
}

// Answer is one word asked.
type Answer struct {
	Word  string
	Right bool
}

// Vocab is the trainer of the database, with the table of its boxes (shared/vocab/boxes.json).
type Vocab struct {
	DB    *sql.DB
	Boxes shared.Boxes
}

// NextBox: right is one box up, due after that box's days (the last box stays, due after the longest). Wrong is box 1, due
// tomorrow.
func (v *Vocab) NextBox(box int64, right bool, today time.Time) (int64, string) {
	due := func(days int) string { return today.AddDate(0, 0, days).Format("2006-01-02") }
	switch {
	case !right:
		return 1, due(v.Boxes.Days[0])
	case box >= int64(v.Boxes.MaxBox):
		return int64(v.Boxes.MaxBox), due(v.Boxes.Days[v.Boxes.MaxBox])
	}
	return box + 1, due(v.Boxes.Days[box])
}

// Check is the list as it is kept (trimmed); a *game.Refused 'bad-lang', 'empty' or 'too-long'.
func Check(lang, name string, words []VocabWord) (string, []VocabWord, error) {
	if !IsLang(lang) {
		return "", nil, &game.Refused{Code: "bad-lang"}
	}
	name = pytext.Strip(name)
	kept := make([]VocabWord, 0, len(words))
	empty := false
	for _, w := range words {
		w = VocabWord{De: pytext.Strip(w.De), Foreign: pytext.Strip(w.Foreign)}
		empty = empty || w.De == "" || w.Foreign == ""
		kept = append(kept, w)
	}
	if name == "" || len(kept) == 0 || empty {
		return "", nil, &game.Refused{Code: "empty"}
	}
	tooLong := utf8.RuneCountInString(name) > MaxName || len(kept) > MaxWords
	for _, w := range kept {
		tooLong = tooLong || utf8.RuneCountInString(w.De) > MaxSide || utf8.RuneCountInString(w.Foreign) > MaxSide
	}
	if tooLong {
		return "", nil, &game.Refused{Code: "too-long"}
	}
	return name, kept, nil
}

func list(ctx context.Context, qs *q.Queries, id int64) (VocabList, error) {
	row, err := qs.VocabListRow(ctx, id)
	if err != nil {
		return VocabList{}, err
	}
	rows, err := qs.VocabWords(ctx, id)
	if err != nil {
		return VocabList{}, err
	}
	words := make([]VocabWord, 0, len(rows))
	for _, w := range rows {
		words = append(words, VocabWord{De: w.De, Foreign: w.Foreign})
	}
	return VocabList{ID: row.ID, Lang: row.Lang, Name: row.Name, Words: words}, nil
}

func writeWords(ctx context.Context, tx *q.Queries, listID int64, words []VocabWord) error {
	if err := tx.VocabDeleteWords(ctx, listID); err != nil {
		return err
	}
	for i, w := range words {
		if err := tx.VocabInsertWord(ctx, q.VocabInsertWordParams{
			ListID: listID, Position: int64(i), De: w.De, Foreign: w.Foreign,
		}); err != nil {
			return err
		}
	}
	return nil
}

// Create makes a new list; a *game.Refused 'too-many' past MaxLists in that language, and as Check.
func (v *Vocab) Create(ctx context.Context, personID int64, lang, name string, words []VocabWord) (VocabList, error) {
	name, words, err := Check(lang, name, words)
	if err != nil {
		return VocabList{}, err
	}
	var id int64
	err = db.InTx(ctx, v.DB, func(tx *q.Queries) error {
		count, err := tx.VocabCountLists(ctx, q.VocabCountListsParams{PersonID: personID, Lang: lang})
		if err != nil {
			return err
		}
		if count >= MaxLists {
			return &game.Refused{Code: "too-many"}
		}
		if id, err = tx.VocabInsertList(ctx, q.VocabInsertListParams{PersonID: personID, Lang: lang, Name: name}); err != nil {
			return err
		}
		return writeWords(ctx, tx, id, words)
	})
	if err != nil {
		return VocabList{}, err
	}
	return list(ctx, q.New(v.DB), id)
}

// Update changes one of his lists; a *game.Refused 'unknown' for a list that isn't his, and as Create.
func (v *Vocab) Update(ctx context.Context, personID, listID int64, lang, name string, words []VocabWord) (VocabList, error) {
	name, words, err := Check(lang, name, words)
	if err != nil {
		return VocabList{}, err
	}
	err = db.InTx(ctx, v.DB, func(tx *q.Queries) error {
		if err := owns(ctx, tx, personID, listID); err != nil {
			return err
		}
		old, err := tx.VocabListRow(ctx, listID)
		if err != nil {
			return err
		}
		if old.Lang != lang {
			count, err := tx.VocabCountLists(ctx, q.VocabCountListsParams{PersonID: personID, Lang: lang})
			if err != nil {
				return err
			}
			if count >= MaxLists {
				return &game.Refused{Code: "too-many"}
			}
		}
		if err := tx.VocabUpdateList(ctx, q.VocabUpdateListParams{Lang: lang, Name: name, ID: listID}); err != nil {
			return err
		}
		return writeWords(ctx, tx, listID, words)
	})
	if err != nil {
		return VocabList{}, err
	}
	return list(ctx, q.New(v.DB), listID)
}

// owns is nil for a list of his, else a *game.Refused 'unknown'.
func owns(ctx context.Context, tx *q.Queries, personID, listID int64) error {
	owner, err := tx.VocabOwner(ctx, listID)
	if errors.Is(err, sql.ErrNoRows) || err == nil && owner != personID {
		return &game.Refused{Code: "unknown"}
	}
	return err
}

// Delete takes one of his lists away (how well he knows its words is kept); a *game.Refused 'unknown'.
func (v *Vocab) Delete(ctx context.Context, personID, listID int64) error {
	return db.InTx(ctx, v.DB, func(tx *q.Queries) error {
		if err := owns(ctx, tx, personID, listID); err != nil {
			return err
		}
		if err := tx.VocabDeleteWords(ctx, listID); err != nil {
			return err
		}
		return tx.VocabDeleteList(ctx, listID)
	})
}

// State is his lists, how well he knows each word, and (with seen) the keys of his latest results the server has.
func (v *Vocab) State(ctx context.Context, personID int64, seen bool) (VocabState, error) {
	qs := q.New(v.DB)
	state := VocabState{Lists: []VocabList{}, Progress: map[string]VocabBox{}}
	ids, err := qs.VocabListIDs(ctx, personID)
	if err != nil {
		return state, err
	}
	for _, id := range ids {
		one, err := list(ctx, qs, id)
		if err != nil {
			return state, err
		}
		state.Lists = append(state.Lists, one)
	}
	progress, err := qs.VocabProgress(ctx, personID)
	if err != nil {
		return state, err
	}
	for _, p := range progress {
		state.Progress[p.Word] = VocabBox{Box: p.Box, Due: p.Due}
	}
	if seen {
		latest, err := qs.VocabSeen(ctx, q.VocabSeenParams{PersonID: personID, Limit: keys.Seen})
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

// Record is one round's first answers, counted once (by its key); a word of the other language is skipped.
func (v *Vocab) Record(ctx context.Context, personID int64, key, lang string, answers []Answer) error {
	today := clock.Today()
	day, _ := time.Parse("2006-01-02", today)
	return db.InTx(ctx, v.DB, func(tx *q.Queries) error {
		if err := tx.VocabForgetKeys(ctx, q.VocabForgetKeysParams{PersonID: personID, Day: keys.ForgetBefore(today)}); err != nil {
			return err
		}
		inserted, err := tx.VocabTakeKey(ctx, q.VocabTakeKeyParams{PersonID: personID, Key: key, Day: today})
		if err != nil || inserted != 1 {
			return err
		}
		for _, answer := range answers {
			if !IsLang(lang) || !strings.HasPrefix(answer.Word, lang+":") {
				continue
			}
			box, err := tx.VocabBox(ctx, q.VocabBoxParams{PersonID: personID, Word: answer.Word})
			if errors.Is(err, sql.ErrNoRows) {
				box, err = 0, nil
			}
			if err != nil {
				return err
			}
			box, due := v.NextBox(box, answer.Right, day)
			if err := tx.VocabStore(ctx, q.VocabStoreParams{PersonID: personID, Word: answer.Word, Box: box, Due: due}); err != nil {
				return err
			}
		}
		return nil
	})
}
