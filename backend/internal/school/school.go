// Package school is the Lehrplan 21 ladders: the School's Zählen (MA.1.A.2) and Rechnen (MA.1.A.3), the Reimhaus's Reimen
// (D.1.A.1), the Musterwerkstatt's Muster, the Kalender's Zeit, the Spielwelt's Raum and the Trommelhaus's Rhythmus
// (school.py). The names say "school" for all of them. A ladder moves up one step when, of her last answered tasks at its
// step (two visits' worth), no more than the ladder's allowed misses were wrong on the first try; it never moves down by
// itself. Step 6 is "fertig". The page keeps the same rule (src/core/ladders.ts) to go on while the server is away; the
// server is the truth.
package school

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/frankandreas/brightville/backend-go/internal/clock"
	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/db/q"
	"github.com/frankandreas/brightville/backend-go/internal/game"
	"github.com/frankandreas/brightville/backend-go/internal/keys"
	"github.com/frankandreas/brightville/backend-go/internal/pyjson"
	"github.com/frankandreas/brightville/backend-go/internal/shared"
)

const (
	FirstStep = 1
	LastStep  = 6
)

// SchoolLadder is where one ladder stands: its step and her latest answers at it. The JSON is what the page reads. (The type
// names of the lessons are all different: Huma's registry holds each name once.)
type SchoolLadder struct {
	Step   int64  `json:"step"`
	Window []bool `json:"window"`
}

// Result is a visit's answers at one ladder.
type Result struct {
	Step    int64
	Results []bool
}

// School is the ladders of the database; each one's window and misses come from the file the page reads too
// (shared/ladders.json), so the device and the server never move her differently.
type School struct {
	DB      *sql.DB
	Ladders []shared.Ladder
}

// Apply is her new answers at `step`: the latest `size` are kept; enough of them with at most `misses` missed move her up.
func Apply(step int64, recent, results []bool, size, misses int) (int64, []bool) {
	if step >= LastStep {
		return LastStep, []bool{}
	}
	kept := append(append([]bool{}, recent...), results...)
	if len(kept) > size {
		kept = kept[len(kept)-size:]
	}
	missed := 0
	for _, right := range kept {
		if !right {
			missed++
		}
	}
	if len(kept) >= size && missed <= misses {
		return step + 1, []bool{}
	}
	return step, kept
}

func ladder(ctx context.Context, qs *q.Queries, personID int64, id string) (int64, []bool, error) {
	row, err := qs.SchoolLadder(ctx, q.SchoolLadderParams{PersonID: personID, Ladder: id})
	if errors.Is(err, sql.ErrNoRows) {
		// A child who used the School before the ladders has a Rechnen row from the migration (step 2)
		return FirstStep, []bool{}, nil
	}
	if err != nil {
		return 0, nil, err
	}
	recent := []bool{}
	if err := json.Unmarshal([]byte(row.Recent), &recent); err != nil {
		return 0, nil, err
	}
	return row.Step, recent, nil
}

func store(ctx context.Context, qs *q.Queries, personID int64, id string, step int64, recent []bool) error {
	return qs.SchoolStore(ctx, q.SchoolStoreParams{PersonID: personID, Ladder: id, Step: step, Recent: pyjson.DumpsBools(recent)})
}

// State is her ladders, and the keys of her latest results the server has: a device lets those go even when the answer to
// sending them was lost. The ladders' names are the keys of the JSON, beside "seen".
func (s *School) State(ctx context.Context, personID int64, _ bool) (map[string]any, error) {
	qs := q.New(s.DB)
	out := map[string]any{}
	for _, l := range s.Ladders {
		step, recent, err := ladder(ctx, qs, personID, l.ID)
		if err != nil {
			return nil, err
		}
		out[l.ID] = SchoolLadder{Step: step, Window: recent}
	}
	seen, err := qs.SchoolSeen(ctx, q.SchoolSeenParams{PersonID: personID, Limit: keys.Seen})
	if err != nil {
		return nil, err
	}
	if seen == nil {
		seen = []string{}
	}
	out["seen"] = seen
	return out, nil
}

// Record is one visit's answers, counted once (by its key), each ladder only if it was asked at the step it is at now. A
// ladder that has no entry in results, or no answers, is left as it is.
func (s *School) Record(ctx context.Context, personID int64, key string, results map[string]*Result) error {
	today := clock.Today()
	return db.InTx(ctx, s.DB, func(tx *q.Queries) error {
		if err := tx.SchoolForgetKeys(ctx, q.SchoolForgetKeysParams{PersonID: personID, Day: keys.ForgetBefore(today)}); err != nil {
			return err
		}
		inserted, err := tx.SchoolTakeKey(ctx, q.SchoolTakeKeyParams{PersonID: personID, Key: key, Day: today})
		if err != nil || inserted != 1 {
			return err
		}
		for _, l := range s.Ladders {
			result := results[l.ID]
			if result == nil || len(result.Results) == 0 {
				continue
			}
			step, recent, err := ladder(ctx, tx, personID, l.ID)
			if err != nil {
				return err
			}
			if result.Step != step {
				continue
			}
			step, recent = Apply(step, recent, result.Results, l.Window, l.Misses)
			if err := store(ctx, tx, personID, l.ID, step, recent); err != nil {
				return err
			}
		}
		return nil
	})
}

// SetStep: a parent puts a ladder at a step; her latest answers start over. A *game.Refused 'unknown' or 'bad_step'.
func (s *School) SetStep(ctx context.Context, personID int64, id string, step int64) error {
	known := false
	for _, l := range s.Ladders {
		known = known || l.ID == id
	}
	if !known {
		return &game.Refused{Code: "unknown"}
	}
	if step < FirstStep || step > LastStep {
		return &game.Refused{Code: "bad_step"}
	}
	return db.InTx(ctx, s.DB, func(tx *q.Queries) error {
		return store(ctx, tx, personID, id, step, []bool{})
	})
}
