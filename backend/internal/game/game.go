// Package game is the rules that touch Stars: earning visits, rounds of play, play time, the daily numbers, the parent's
// settings (game.py). Every change is one transaction; inside it only the transaction is used (there is one connection).
package game

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sync/atomic"
	"time"

	"github.com/frankandreas/brightville/backend-go/internal/clock"
	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/db/q"
	"github.com/frankandreas/brightville/backend-go/internal/shared"
)

// The levels of a child.
const (
	Kindergarten = "kindergarten"
	Oberstufe    = "oberstufe"
)

// State is a player as of today. The JSON is what the page reads (asdict).
type State struct {
	Stars       int64  `json:"stars"`
	Day         string `json:"day"`
	Visits      int64  `json:"visits"`
	DailyGoal   int64  `json:"daily_goal"`
	PlaySeconds int64  `json:"play_seconds"`
	PlayMinutes *int64 `json:"play_minutes"`
	// Savings are Stars saved before the shop came (stage 7): they count half there, and never more than the Stars she has
	Savings int64 `json:"savings"`
	// Level is 'kindergarten' or 'oberstufe': at Oberstufe only the buildings with Oberstufe content open
	Level string `json:"level"`
}

// GoalReached tells whether today's goal is.
func (s State) GoalReached() bool { return s.Visits >= s.DailyGoal }

// TimeUp tells whether today's play time is used up.
func (s State) TimeUp() bool { return s.PlayMinutes != nil && s.PlaySeconds >= *s.PlayMinutes*60 }

// Refused is a round or purchase that can't be done right now; Code says why: locked, time_up, poor, soon, or key_used (the
// key of a visit or round from another day: each key stands for one thing for good), and the shops' own.
type Refused struct{ Code string }

func (r *Refused) Error() string { return r.Code }

// TooSoon is an earning visit sooner after the one before than its Stars can be earned: the page keeps it and sends it
// again after RetryAfter seconds, so nothing is lost; Stars just can't be sent faster than a child earns them.
type TooSoon struct{ RetryAfter int }

func (t *TooSoon) Error() string { return fmt.Sprintf("too soon, again in %d s", t.RetryAfter) }

var cooldown atomic.Bool

func init() { cooldown.Store(true) }

// SetCooldown turns the cool-down between visits on or off. Off only in tests whose clock stands still; the returned
// function puts back what was.
func SetCooldown(on bool) (restore func()) {
	was := cooldown.Swap(on)
	return func() { cooldown.Store(was) }
}

// Row is the player as of today: yesterday's visits and play time count for nothing.
func Row(ctx context.Context, qs *q.Queries, personID int64) (State, error) {
	row, err := qs.PlayerRow(ctx, personID)
	today := clock.Today()
	if errors.Is(err, sql.ErrNoRows) {
		return State{Day: today, DailyGoal: 2, Level: Kindergarten}, nil
	}
	if err != nil {
		return State{}, err
	}
	state := State{
		Stars: row.Stars, Day: today, DailyGoal: row.DailyGoal, Savings: row.Savings, Level: row.Level,
	}
	if row.PlayMinutes.Valid {
		minutes := row.PlayMinutes.Int64
		state.PlayMinutes = &minutes
	}
	if row.Day == today {
		state.Visits, state.PlaySeconds = row.Visits, row.PlaySeconds
	}
	return state, nil
}

// Store writes the state. Savings are part of the Stars: whatever takes Stars (a round, a parent's change) takes them
// down too.
func Store(ctx context.Context, qs *q.Queries, personID int64, state *State) error {
	state.Savings = max(0, min(state.Savings, state.Stars))
	minutes := sql.NullInt64{}
	if state.PlayMinutes != nil {
		minutes = sql.NullInt64{Int64: *state.PlayMinutes, Valid: true}
	}
	return qs.UpsertPlayer(ctx, q.UpsertPlayerParams{
		PersonID: personID, Stars: state.Stars, Day: state.Day, Visits: state.Visits, PlaySeconds: state.PlaySeconds,
		DailyGoal: state.DailyGoal, PlayMinutes: minutes, Savings: state.Savings, Level: state.Level,
	})
}

// CheckOpen: at Oberstufe a building without Oberstufe content is closed ("Bald"): Refused "soon".
func CheckOpen(state State, building shared.Building) error {
	if state.Level == Oberstufe && !building.Oberstufe {
		return &Refused{"soon"}
	}
	return nil
}

func maxStars(state State, building shared.Building) int64 {
	if state.Level == Oberstufe && building.OberstufeMaxStars != nil {
		return int64(*building.OberstufeMaxStars)
	}
	return int64(building.MaxStars)
}

func seen(ctx context.Context, qs *q.Queries, personID int64, key string) (bool, error) {
	_, err := qs.EventByKey(ctx, q.EventByKeyParams{PersonID: personID, Key: key})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// seenToday is a round bought today under this key. A key from another day buys nothing: learn first, every day.
func seenToday(ctx context.Context, qs *q.Queries, personID int64, key string) (bool, error) {
	row, err := qs.EventByKey(ctx, q.EventByKeyParams{PersonID: personID, Key: key})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil && Day(row.At) == clock.Today(), err
}

// Day is the first ten characters of a stored time: its day (a time was written with the home clock).
func Day(at string) string {
	runes := []rune(at)
	return string(runes[:min(len(runes), 10)])
}

// Log writes what happened. It never replaces: an entry, once written, stays (the callers check the key first).
func Log(ctx context.Context, qs *q.Queries, personID int64, key, kind, building string, stars int64) error {
	return qs.InsertEvent(ctx, q.InsertEventParams{
		PersonID: personID, Key: key, Kind: kind, Building: building, Stars: stars, At: clock.Stamp(),
	})
}

func pace(level string, building shared.Building) float64 {
	if level == Oberstufe && building.OberstufeMinSecondsPerStar != nil {
		return *building.OberstufeMinSecondsPerStar
	}
	return building.MinSecondsPerStar
}

// checkPace is the cool-down: a child is in one building at a time, so an earning visit can't end sooner after the one
// before than its Stars take to earn (the building's MinSecondsPerStar). Measured with the server's clock, between the
// arrivals of the two visits, which is longer than the visit itself: generous to a child, not to a script.
func checkPace(ctx context.Context, qs *q.Queries, personID int64, building shared.Building, stars int64, level string) error {
	perStar := pace(level, building)
	if !cooldown.Load() || perStar <= 0 {
		return nil
	}
	last, err := qs.LastVisitAt(ctx, personID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	at, err := time.Parse(time.RFC3339, last)
	if err != nil {
		return fmt.Errorf("the time of the last visit: %w", err)
	}
	since := clock.Now().Sub(at).Seconds()
	needed := float64(stars) * perStar
	if since < needed {
		return &TooSoon{max(1, int(math.Ceil(needed-since)))}
	}
	return nil
}

// Get is the player as of today.
func Get(ctx context.Context, conn *sql.DB, personID int64) (State, error) {
	return Row(ctx, q.New(conn), personID)
}

// Visit is an earning visit: at most what the building gives, and it counts only with Stars. It returns the new state and
// whether this visit reached today's goal. A key seen before changes nothing.
func Visit(ctx context.Context, conn *sql.DB, personID int64, building shared.Building, stars int64, key string) (State, bool, error) {
	var now State
	reached := false
	err := db.InTx(ctx, conn, func(tx *q.Queries) error {
		var err error
		if now, err = Row(ctx, tx, personID); err != nil {
			return err
		}
		if err := CheckOpen(now, building); err != nil {
			return err
		}
		earned := min(stars, maxStars(now, building))
		if earned <= 0 {
			return nil
		}
		if known, err := seen(ctx, tx, personID, key); err != nil || known {
			return err
		}
		if err := checkPace(ctx, tx, personID, building, earned, now.Level); err != nil {
			return err
		}
		before := now.GoalReached()
		now.Stars += earned
		now.Visits++
		if err := Store(ctx, tx, personID, &now); err != nil {
			return err
		}
		if err := Log(ctx, tx, personID, key, "visit", building.ID, earned); err != nil {
			return err
		}
		reached = !before && now.GoalReached()
		if reached {
			// Kept with the goal of the day, so raising the goal later doesn't take the day back
			return tx.InsertGoalDay(ctx, q.InsertGoalDayParams{PersonID: personID, Day: now.Day, Goal: now.DailyGoal})
		}
		return nil
	})
	if err != nil {
		return State{}, false, err
	}
	return now, reached, nil
}

// FreeVisit is a visit to a free building: no Stars either way, only remembered for the logbook and the stickers.
func FreeVisit(ctx context.Context, conn *sql.DB, personID int64, building shared.Building, key string) error {
	return db.InTx(ctx, conn, func(tx *q.Queries) error {
		now, err := Row(ctx, tx, personID)
		if err != nil {
			return err
		}
		if err := CheckOpen(now, building); err != nil {
			return err
		}
		if known, err := seen(ctx, tx, personID, key); err != nil || known {
			return err
		}
		return Log(ctx, tx, personID, key, "free", building.ID, 0)
	})
}

// Play buys one round. Learn first: never before today's goal; then the play time, then the price.
func Play(ctx context.Context, conn *sql.DB, personID int64, building shared.Building, key string) (State, error) {
	var now State
	err := db.InTx(ctx, conn, func(tx *q.Queries) error {
		var err error
		if now, err = Row(ctx, tx, personID); err != nil {
			return err
		}
		// Sent again because the answer was lost: the round is bought already
		if today, err := seenToday(ctx, tx, personID, key); err != nil || today {
			return err
		}
		if err := CheckOpen(now, building); err != nil {
			return err
		}
		switch {
		case !now.GoalReached():
			return &Refused{"locked"}
		case now.TimeUp():
			return &Refused{"time_up"}
		case now.Stars < int64(building.Cost):
			return &Refused{"poor"}
		}
		// A key from another day (after the rules, so a page left open overnight still hears why the door is shut):
		// writing it would replace that day's entry, so it buys nothing
		if known, err := seen(ctx, tx, personID, key); err != nil {
			return err
		} else if known {
			return &Refused{"key_used"}
		}
		now.Stars -= int64(building.Cost)
		if err := Store(ctx, tx, personID, &now); err != nil {
			return err
		}
		return Log(ctx, tx, personID, key, "play", building.ID, -int64(building.Cost))
	})
	if err != nil {
		return State{}, err
	}
	return now, nil
}

// AddPlayTime adds seconds of play to today's.
func AddPlayTime(ctx context.Context, conn *sql.DB, personID int64, seconds int64) (State, error) {
	var now State
	err := db.InTx(ctx, conn, func(tx *q.Queries) error {
		var err error
		if now, err = Row(ctx, tx, personID); err != nil {
			return err
		}
		now.PlaySeconds += seconds
		return Store(ctx, tx, personID, &now)
	})
	if err != nil {
		return State{}, err
	}
	return now, nil
}

// Rules are a parent's settings: stars and level are nil when left out.
type Rules struct {
	DailyGoal   int64
	PlayMinutes *int64
	Stars       *int64
	Level       *string
}

// SetRules saves a parent's settings; today's visits and play time stay as they are, the Stars too when Stars is nil and
// the level when Level is nil.
func SetRules(ctx context.Context, conn *sql.DB, personID int64, rules Rules) (State, error) {
	var now State
	err := db.InTx(ctx, conn, func(tx *q.Queries) error {
		var err error
		if now, err = Row(ctx, tx, personID); err != nil {
			return err
		}
		now.DailyGoal, now.PlayMinutes = rules.DailyGoal, rules.PlayMinutes
		if rules.Stars != nil {
			now.Stars = *rules.Stars
		}
		if rules.Level != nil {
			now.Level = *rules.Level
		}
		return Store(ctx, tx, personID, &now)
	})
	if err != nil {
		return State{}, err
	}
	return now, nil
}
