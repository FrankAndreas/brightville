// Package writing is Schreiben: her words and sentences (written by the parents), how well she knows each letter, and how
// many new letters she may meet today (writing.py). The page keeps the same rules (src/core/writing/levels.ts) to go on
// while the server is away; the server is the truth.
package writing

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/frankandreas/brightville/backend-go/internal/clock"
	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/db/q"
	"github.com/frankandreas/brightville/backend-go/internal/game"
	"github.com/frankandreas/brightville/backend-go/internal/keys"
	"github.com/frankandreas/brightville/backend-go/internal/pydate"
	"github.com/frankandreas/brightville/backend-go/internal/pytext"
)

const (
	// The capitals, umlauts and digits of the Basisschrift (src/core/writing/basisschrift.json)
	glyphs   = "ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÜ0123456789"
	MaxText  = 30
	MaxTexts = 20
	// 1 the full letter, 2 dots, 3 only the start dot, 4 known (no help); a letter not introduced has no row
	FirstLevel = 1
	Known      = 4
	// Three in a row, up or down
	streakNeeded = 3
	newADay      = 2
)

// Write is one letter she wrote.
type Write struct {
	Key   string
	Glyph string
	Level int64
	Clean bool
}

// WritingLetter is how well she knows one letter. The JSON is what the page reads. (The type names of the lessons are all
// different: Huma's registry holds each name once.)
type WritingLetter struct {
	Level       int64   `json:"level"`
	Streak      int64   `json:"streak"`
	PractisedAt *string `json:"practised_at"`
}

// WritingState is her texts, her letters and how many new ones she may meet today.
type WritingState struct {
	Texts        []string                 `json:"texts"`
	Letters      map[string]WritingLetter `json:"letters"`
	NewLeftToday int64                    `json:"new_left_today"`
}

// Writing is the lesson of the database.
type Writing struct{ DB *sql.DB }

// Normalize is a text as it is kept: capitals, single spaces, nothing around. NFKC first: an umlaut pasted as letter + mark
// becomes one letter, "ﬁ" two, full-width ＭＩＡ plain MIA.
func Normalize(text string) string {
	var out strings.Builder
	space := false
	for _, r := range norm.NFKC.String(text) {
		if pytext.IsSpace(r) {
			space = true
			continue
		}
		if space {
			out.WriteByte(' ')
		}
		space = false
		out.WriteRune(r)
	}
	if space {
		out.WriteByte(' ')
	}
	return strings.ToUpper(pytext.Strip(out.String()))
}

// Check is the texts as they are kept; a *game.Refused 'empty', 'letters', 'too-long', 'exists' or 'too-many'.
func Check(texts []string) ([]string, error) {
	if len(texts) > MaxTexts {
		return nil, &game.Refused{Code: "too-many"}
	}
	out := make([]string, 0, len(texts))
	for _, raw := range texts {
		text := Normalize(raw)
		if text == "" {
			return nil, &game.Refused{Code: "empty"}
		}
		// "ß".upper() is "SS": a word the parents typed must not change its spelling unseen
		if strings.Contains(raw, "ß") || !onlyGlyphs(text) {
			return nil, &game.Refused{Code: "letters"}
		}
		if utf8.RuneCountInString(text) > MaxText {
			return nil, &game.Refused{Code: "too-long"}
		}
		for _, kept := range out {
			if kept == text {
				return nil, &game.Refused{Code: "exists"}
			}
		}
		out = append(out, text)
	}
	return out, nil
}

func onlyGlyphs(text string) bool {
	for _, r := range text {
		if r != ' ' && !strings.ContainsRune(glyphs, r) {
			return false
		}
	}
	return true
}

// SetTexts replaces her texts.
func (w *Writing) SetTexts(ctx context.Context, personID int64, texts []string) error {
	kept, err := Check(texts)
	if err != nil {
		return err
	}
	return db.InTx(ctx, w.DB, func(tx *q.Queries) error {
		if err := tx.WritingDeleteTexts(ctx, personID); err != nil {
			return err
		}
		for i, text := range kept {
			if err := tx.WritingInsertText(ctx, q.WritingInsertTextParams{PersonID: personID, Position: int64(i), Text: text}); err != nil {
				return err
			}
		}
		return nil
	})
}

// newLeftToday: two new letters a day; one while three or more sit at the first level, none while five or more do. The
// day's pace is set by the letters from before it, so the round's first new letter doesn't take its second's place.
// `day` may be another day than today, for a letter met on the device while the server was away. Its letters at level 1 are
// counted as they are now, not as they were that day: it errs towards one more new letter, never one fewer.
func newLeftToday(ctx context.Context, qs *q.Queries, personID int64, day string) (int64, error) {
	weak, err := qs.WritingWeakLetters(ctx, q.WritingWeakLettersParams{PersonID: personID, Level: FirstLevel, IntroducedOn: day})
	if err != nil {
		return 0, err
	}
	base := int64(newADay)
	switch {
	case weak >= 5:
		base = 0
	case weak >= 3:
		base = 1
	}
	met, err := qs.WritingMetOn(ctx, q.WritingMetOnParams{PersonID: personID, IntroducedOn: day})
	if err != nil {
		return 0, err
	}
	return max(0, base-met), nil
}

// State is her texts, her letters and how many new ones she may meet today.
func (w *Writing) State(ctx context.Context, personID int64) (WritingState, error) {
	qs := q.New(w.DB)
	state := WritingState{Letters: map[string]WritingLetter{}}
	var err error
	if state.Texts, err = qs.WritingTexts(ctx, personID); err != nil {
		return state, err
	}
	if state.Texts == nil {
		state.Texts = []string{}
	}
	letters, err := qs.WritingLetters(ctx, personID)
	if err != nil {
		return state, err
	}
	for _, l := range letters {
		letter := WritingLetter{Level: l.Level, Streak: l.Streak}
		if l.PractisedAt.Valid {
			letter.PractisedAt = &l.PractisedAt.String
		}
		state.Letters[l.Glyph] = letter
	}
	state.NewLeftToday, err = newLeftToday(ctx, qs, personID, clock.Today())
	return state, err
}

// theDay is the day a new letter was met on the device: today when not given, not a date, later than today, or further back
// than a write's key is kept (a device clock reset to an old date would put every new letter on one day).
func theDay(day *string) string {
	today := clock.Today()
	earliest := keys.ForgetBefore(today)
	if day == nil || *day == "" {
		return today
	}
	date, ok := pydate.FromISO(*day)
	if !ok {
		return today
	}
	on := pydate.ISO(date)
	if earliest <= on && on <= today {
		return on
	}
	return today
}

// Introduce: she wrote a new letter three times (on `day`, if the device kept it while the server was away): it is at the
// first level now. A *game.Refused 'unknown' or 'no_new_today'. Meeting a letter twice is meeting it once: no key needed.
func (w *Writing) Introduce(ctx context.Context, personID int64, glyph string, day *string) error {
	if utf8.RuneCountInString(glyph) != 1 || !strings.Contains(glyphs, glyph) {
		return &game.Refused{Code: "unknown"}
	}
	return db.InTx(ctx, w.DB, func(tx *q.Queries) error {
		known, err := tx.WritingLetterKnown(ctx, q.WritingLetterKnownParams{PersonID: personID, Glyph: glyph})
		if err != nil || known {
			return err
		}
		on := theDay(day)
		left, err := newLeftToday(ctx, tx, personID, on)
		if err != nil {
			return err
		}
		if left <= 0 {
			return &game.Refused{Code: "no_new_today"}
		}
		return tx.WritingInsertLetter(ctx, q.WritingInsertLetterParams{
			PersonID: personID, Glyph: glyph, Level: FirstLevel, IntroducedOn: on,
		})
	})
}

// Apply is one write: three clean in a row up a level, three bumpy down one; the other kind starts the count again.
func Apply(level, streak int64, clean bool) (int64, int64) {
	if clean {
		streak = max(streak, 0) + 1
	} else {
		streak = min(streak, 0) - 1
	}
	switch {
	case streak >= streakNeeded:
		return min(level+1, Known), 0
	case streak <= -streakNeeded:
		return max(level-1, FirstLevel), 0
	}
	return level, streak
}

// Record counts each write once (by its key), and only one shown at the letter's level now.
func (w *Writing) Record(ctx context.Context, personID int64, writes []Write) error {
	at := clock.Stamp()
	today := clock.Today()
	forget := keys.ForgetBefore(today)
	return db.InTx(ctx, w.DB, func(tx *q.Queries) error {
		if err := tx.WritingForgetKeys(ctx, q.WritingForgetKeysParams{PersonID: personID, Day: forget}); err != nil {
			return err
		}
		for _, write := range writes {
			row, err := tx.WritingLetter(ctx, q.WritingLetterParams{PersonID: personID, Glyph: write.Glyph})
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			if row.Level != write.Level {
				continue
			}
			first, err := tx.WritingTakeKey(ctx, q.WritingTakeKeyParams{PersonID: personID, Key: write.Key, Day: today})
			if err != nil {
				return err
			}
			if first != 1 {
				continue
			}
			level, streak := Apply(row.Level, row.Streak, write.Clean)
			if err := tx.WritingUpdateLetter(ctx, q.WritingUpdateLetterParams{
				Level: level, Streak: streak, PractisedAt: sql.NullString{String: at, Valid: true},
				PersonID: personID, Glyph: write.Glyph,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}
