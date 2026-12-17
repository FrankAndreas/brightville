// Package stickers is the stickers: rare milestones a child works toward, and the logbook of what the child did, day by day
// (stickers.py).
//
// Both are worked out from `events` (every earning visit, round bought and free visit, kept since stage 4) and
// `goal_days` (older days written down once by a migration), so a child's history from before stickers existed counts
// too. The catalogue is shared/stickers.json, the same file the page reads. An earned sticker is never taken back.
package stickers

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/frankandreas/brightville/backend-go/internal/clock"
	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/db/q"
	"github.com/frankandreas/brightville/backend-go/internal/shared"
	"github.com/frankandreas/brightville/backend-go/internal/wardrobe"
)

// Stickers are the stickers of the database, with the catalogue and the wardrobe (a sticker can bring a gift).
type Stickers struct {
	DB       *sql.DB
	Data     *shared.Data
	Wardrobe *wardrobe.Wardrobe
}

// Facts are what the rules count.
type Facts struct {
	Visits map[string]int // earning and free visits per building
	Stars  int            // Stars earned in all
	// Different is the earning buildings visited at least once
	Different int
	GoalDays  int
	// BestStreak is the most days in a row with the goal reached
	BestStreak int
}

// goalDays are the days the goal was reached, as written down: by the visit that reached it, and for the days from before that
// was kept, once by a migration (db.py). Changing the goal never changes a day gone by.
func goalDays(ctx context.Context, qs *q.Queries, personID int64) (map[string]bool, error) {
	days, err := qs.GoalDays(ctx, personID)
	set := make(map[string]bool, len(days))
	for _, d := range days {
		set[d] = true
	}
	return set, err
}

func bestStreak(days map[string]bool) (int, error) {
	dates := make([]time.Time, 0, len(days))
	for d := range days {
		date, err := time.Parse("2006-01-02", d)
		if err != nil {
			return 0, fmt.Errorf("the goal day %q: %w", d, err)
		}
		dates = append(dates, date)
	}
	sort.Slice(dates, func(i, j int) bool { return dates[i].Before(dates[j]) })
	best, run := 0, 0
	var previous time.Time
	for i, day := range dates {
		if i > 0 && day.Sub(previous) == 24*time.Hour {
			run++
		} else {
			run = 1
		}
		best = max(best, run)
		previous = day
	}
	return best, nil
}

func (s *Stickers) facts(ctx context.Context, qs *q.Queries, personID int64) (Facts, error) {
	visits, err := qs.VisitsPerBuilding(ctx, personID)
	if err != nil {
		return Facts{}, err
	}
	f := Facts{Visits: map[string]int{}}
	for _, v := range visits {
		f.Visits[v.Building] = int(v.N)
	}
	earned, err := qs.StarsEarned(ctx, personID)
	if err != nil {
		return Facts{}, err
	}
	f.Stars, f.Different = int(earned.Stars), int(earned.Different)
	days, err := goalDays(ctx, qs, personID)
	if err != nil {
		return Facts{}, err
	}
	f.GoalDays = len(days)
	f.BestStreak, err = bestStreak(days)
	return f, err
}

// Earned tells whether the facts earn the sticker.
func Earned(sticker shared.Sticker, f Facts) bool {
	rule := sticker.Rule
	switch {
	case rule.Visits != nil:
		total := 0
		for _, b := range rule.Buildings {
			total += f.Visits[b]
		}
		return total >= *rule.Visits
	case rule.Different != nil:
		return f.Different >= *rule.Different
	case rule.Streak != nil:
		return f.BestStreak >= *rule.Streak
	case rule.GoalDays != nil:
		return f.GoalDays >= *rule.GoalDays
	case rule.Stars != nil:
		return f.Stars >= *rule.Stars
	}
	return false
}

// Award gives every sticker the child has earned and doesn't have yet; it returns the new ones, in catalogue order. Worked
// out without the write lock, which is taken only when there is something to give: the page asks with every refresh. Two
// requests at once can't give one twice: the table keeps one row per child and sticker. The write finishes when the
// client hangs up.
func (s *Stickers) Award(ctx context.Context, personID int64) ([]string, error) {
	qs := q.New(s.DB)
	haveIDs, err := qs.StickerIDs(ctx, personID)
	if err != nil {
		return nil, err
	}
	f, err := s.facts(ctx, qs, personID)
	if err != nil {
		return nil, err
	}
	var due []string
	for _, sticker := range s.Data.Stickers {
		if !slices.Contains(haveIDs, sticker.ID) && Earned(sticker, f) {
			due = append(due, sticker.ID)
		}
	}
	if len(due) == 0 {
		// A sticker from before the shop came still brings its gift
		_, err := s.Wardrobe.GiveGifts(ctx, personID)
		return []string{}, err
	}
	at := clock.Stamp()
	added := []string{}
	write := context.WithoutCancel(ctx)
	err = db.InTx(write, s.DB, func(tx *q.Queries) error {
		for _, id := range due {
			n, err := tx.InsertSticker(write, q.InsertStickerParams{PersonID: personID, StickerID: id, EarnedAt: at})
			if err != nil {
				return err
			}
			if n > 0 {
				added = append(added, id)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	_, err = s.Wardrobe.GiveGifts(ctx, personID)
	return added, err
}

// Held is a sticker a child has.
type Held struct {
	ID       string `json:"id"`
	EarnedAt string `json:"earned_at"`
	Seen     bool   `json:"seen"`
}

// Listing is the stickers a child has, the first earned first.
func (s *Stickers) Listing(ctx context.Context, personID int64) ([]Held, error) {
	return listing(ctx, q.New(s.DB), personID)
}

func listing(ctx context.Context, qs *q.Queries, personID int64) ([]Held, error) {
	rows, err := qs.ListStickers(ctx, personID)
	if err != nil {
		return nil, err
	}
	listed := make([]Held, 0, len(rows))
	for _, r := range rows {
		listed = append(listed, Held{r.StickerID, r.EarnedAt, r.Seen != 0})
	}
	return listed, nil
}

// MarkSeen notes that the child has seen these stickers.
func (s *Stickers) MarkSeen(ctx context.Context, personID int64, ids []string) error {
	return db.InTx(ctx, s.DB, func(tx *q.Queries) error {
		for _, id := range ids {
			if err := tx.MarkSeen(ctx, q.MarkSeenParams{PersonID: personID, StickerID: id}); err != nil {
				return err
			}
		}
		return nil
	})
}

// Entry is one thing done on a day.
type Entry struct {
	Building string `json:"building"`
	Kind     string `json:"kind"`
	Stars    int64  `json:"stars"`
	At       string `json:"at"`
}

// Painting is a painting made on a day.
type Painting struct {
	ID      string `json:"id"`
	Updated int64  `json:"updated"`
}

// Day is a day of the logbook.
type Day struct {
	Day         string     `json:"day"`
	GoalReached bool       `json:"goal_reached"`
	Entries     []Entry    `json:"entries"`
	Stickers    []string   `json:"stickers"`
	Paintings   []Painting `json:"paintings"`
}

// slice is Python's text[from:to]: by characters, and never an error.
func slice(text string, from, to int) string {
	runes := []rune(text)
	from, to = min(from, len(runes)), min(to, len(runes))
	return string(runes[from:to])
}

// Logbook is the days on which something happened, newest first, at most `days` of them and only before `before` (nil: all).
// Times are as at home: an event's time was written with the home clock, so its first ten characters are its day.
//
// Only the shown days are read: the days are picked first (events by SQL; stickers and paintings are few), so a page costs
// the same after years of play.
func (s *Stickers) Logbook(ctx context.Context, personID int64, before *string, days int) ([]Day, error) {
	qs := q.New(s.DB)
	// "YYYY-MM-DD" sorts before every time on that day, so `at < before` means "on an earlier day"
	upper := "9999-12-31T"
	if before != nil && *before != "" {
		upper = *before
	}
	all, err := listing(ctx, qs, personID)
	if err != nil {
		return nil, err
	}
	var earned []Held
	for _, st := range all {
		if st.EarnedAt < upper {
			earned = append(earned, st)
		}
	}
	zone, err := clock.Zone()
	if err != nil {
		return nil, err
	}
	stamps, err := qs.PaintingStamps(ctx, personID)
	if err != nil {
		return nil, err
	}
	type painted struct {
		day string
		p   Painting
	}
	var paintings []painted
	for _, p := range stamps {
		day := time.UnixMilli(p.Updated).In(zone).Format("2006-01-02")
		if day < upper {
			paintings = append(paintings, painted{day, Painting{p.ID, p.Updated}})
		}
	}
	eventDays, err := qs.LogbookDays(ctx, q.LogbookDaysParams{PersonID: personID, At: upper, Limit: int64(days)})
	if err != nil {
		return nil, err
	}
	candidates := map[string]bool{}
	for _, d := range eventDays {
		candidates[d] = true
	}
	for _, st := range earned {
		candidates[slice(st.EarnedAt, 0, 10)] = true
	}
	for _, p := range paintings {
		candidates[p.day] = true
	}
	chosen := make([]string, 0, len(candidates))
	for d := range candidates {
		chosen = append(chosen, d)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(chosen)))
	chosen = chosen[:min(days, len(chosen))]
	if len(chosen) == 0 {
		return []Day{}, nil
	}

	reached, err := goalDays(ctx, qs, personID)
	if err != nil {
		return nil, err
	}
	pages := map[string]*Day{}
	result := make([]Day, len(chosen))
	for i, d := range chosen {
		result[i] = Day{Day: d, GoalReached: reached[d], Entries: []Entry{}, Stickers: []string{}, Paintings: []Painting{}}
		pages[d] = &result[i]
	}
	entries, err := qs.LogbookEntries(ctx, q.LogbookEntriesParams{PersonID: personID, At: chosen[len(chosen)-1], At_2: upper})
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if page, ok := pages[slice(e.At, 0, 10)]; ok {
			page.Entries = append(page.Entries, Entry{e.Building, e.Kind, e.Stars, slice(e.At, 11, 16)})
		}
	}
	for _, st := range earned {
		if page, ok := pages[slice(st.EarnedAt, 0, 10)]; ok {
			page.Stickers = append(page.Stickers, st.ID)
		}
	}
	for _, p := range paintings {
		if page, ok := pages[p.day]; ok {
			page.Paintings = append(page.Paintings, p.p)
		}
	}
	return result, nil
}
