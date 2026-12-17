package api_test

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
	"github.com/frankandreas/brightville/backend-go/internal/clock"
)

// tests/test_logbook.py. Paintings come with their own route later: the one painting is written into the table.

func TestADayListsWhatWasDoneInOrderWithTheStars(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	apitest.SetTime(t, "2026-11-12 15:00")
	visit(mia, "school", 7, "a")
	apitest.SetTime(t, "2026-11-12 15:20")
	mia.Post("/api/free-visits", map[string]any{"building": "malen", "key": "m"})
	apitest.SetTime(t, "2026-11-12 15:40")
	visit(mia, "bibliothek", 9, "b")
	apitest.SetTime(t, "2026-11-12 16:00")
	mia.Post("/api/plays", map[string]any{"building": "arcade", "key": "p"})
	mia.Get("/api/logbook").EqualJSON(`[{
		"day": "2026-11-12", "goal_reached": true,
		"entries": [
			{"building": "school", "kind": "visit", "stars": 7, "at": "15:00"},
			{"building": "malen", "kind": "free", "stars": 0, "at": "15:20"},
			{"building": "bibliothek", "kind": "visit", "stars": 9, "at": "15:40"},
			{"building": "arcade", "kind": "play", "stars": -3, "at": "16:00"}],
		"stickers": [], "paintings": []}]`)
}

func logbookDays(answer *apitest.Response) []string {
	days := []string{}
	for _, d := range answer.List() {
		days = append(days, d.(map[string]any)["day"].(string))
	}
	return days
}

func TestDaysComeNewestFirstOnlyWhenSomethingHappenedAndPageBack(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	for _, d := range []string{"03", "05", "06", "09", "12"} {
		apitest.SetTime(t, "2026-11-"+d+" 10:00")
		visit(mia, "school", 3, d)
	}
	first := mia.Get("/api/logbook?days=3")
	if got := logbookDays(first); !reflect.DeepEqual(got, []string{"2026-11-12", "2026-11-09", "2026-11-06"}) {
		t.Errorf("days %v", got)
	}
	if first.At(0, "goal_reached") != false {
		t.Error("goal_reached")
	}
	older := mia.Get("/api/logbook?days=3&before=2026-11-06")
	if got := logbookDays(older); !reflect.DeepEqual(got, []string{"2026-11-05", "2026-11-03"}) {
		t.Errorf("older days %v", got)
	}
	mia.Get("/api/logbook?before=2026-11-03").EqualJSON(`[]`)
}

func TestAVisitLateInTheEveningBelongsToThatDayAtHome(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	apitest.SetTime(t, "2026-11-12 23:45")
	visit(mia, "school", 3, "late")
	if got := logbookDays(mia.Get("/api/logbook")); !reflect.DeepEqual(got, []string{"2026-11-12"}) {
		t.Errorf("days %v", got)
	}
}

func TestADayShowsTheStickersEarnedAndThePaintingsMadeThatDay(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	for i := 0; i < 10; i++ {
		visit(mia, "school", 3, fmt.Sprintf("v%d", i))
	}
	painted := time.Now().UnixMilli()
	if _, err := w.DB.Exec(
		"INSERT INTO paintings (person_id, id, image, image_type, thumb, thumb_type, updated)"+
			" VALUES (2, 'p-1', x'89504e47', 'image/png', x'89504e47', 'image/png', ?)", painted); err != nil {
		t.Fatal(err)
	}
	zone, err := clock.Zone()
	if err != nil {
		t.Fatal(err)
	}
	paintedDay := time.UnixMilli(painted).In(zone).Format("2006-01-02")
	days := map[string]map[string]any{}
	for _, d := range mia.Get("/api/logbook").List() {
		days[d.(map[string]any)["day"].(string)] = d.(map[string]any)
	}
	if got := days["2026-11-12"]["stickers"]; !reflect.DeepEqual(got, []any{"rechenprofi"}) {
		t.Errorf("stickers %v", got)
	}
	if got := days[paintedDay]["paintings"]; !reflect.DeepEqual(got, []any{map[string]any{"id": "p-1", "updated": float64(painted)}}) {
		t.Errorf("paintings %v", got)
	}
}

func TestBadPagingIsRefused(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	assertStatus(t, mia.Get("/api/logbook?days=0"), 422)
	assertStatus(t, mia.Get("/api/logbook?days=100"), 422)
	assertStatus(t, mia.Get("/api/logbook?before=yesterday"), 422)
}

func TestAParentReadsAChildsLogbookAndStickers(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	for i := 0; i < 10; i++ {
		visit(mia, "school", 3, fmt.Sprintf("v%d", i))
	}
	diary := papa.Get("/api/players/2/diary")
	assertStatus(t, diary, 200)
	days := []string{}
	for _, d := range diary.At("days").([]any) {
		days = append(days, d.(map[string]any)["day"].(string))
	}
	if !reflect.DeepEqual(days, []string{"2026-11-12"}) {
		t.Errorf("days %v", days)
	}
	if diary.At("stickers", 0, "id") != "rechenprofi" {
		t.Errorf("stickers %s", diary.Body)
	}
	// Reading it is not the child seeing it
	if diary.At("stickers", 0, "seen") != false {
		t.Errorf("seen: %s", diary.Body)
	}
}

func TestChildrenCannotReadOtherDiariesAndUnknownPeopleHaveNone(t *testing.T) {
	w := apitest.New(t)
	assertStatus(t, w.As("Mia").Get("/api/players/2/diary"), 403)
	assertStatus(t, w.As("Papa").Get("/api/players/99/diary"), 404)
}
