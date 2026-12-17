package api_test

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
)

// tests/test_stickers.py (its first test, on the catalogue, is in the shared package's tests).

func stickerVisit(b *apitest.Browser, key, building string, stars int) *apitest.Response {
	return visit(b, building, stars, key)
}

func stickerIDs(b *apitest.Browser) []string {
	ids := []string{}
	for _, s := range b.Get("/api/stickers").List() {
		ids = append(ids, s.(map[string]any)["id"].(string))
	}
	return ids
}

func ids(answer *apitest.Response, path ...any) []string {
	got := []string{}
	list, _ := answer.At(path...).([]any)
	for _, s := range list {
		got = append(got, s.(string))
	}
	return got
}

func TestTenVisitsToABuildingEarnItsStickerOnce(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	for i := 0; i < 9; i++ {
		if got := ids(stickerVisit(mia, fmt.Sprintf("v%d", i), "school", 3), "stickers"); len(got) != 0 {
			t.Fatalf("visit %d gave %v", i, got)
		}
	}
	if got := ids(stickerVisit(mia, "v9", "school", 3), "stickers"); !reflect.DeepEqual(got, []string{"rechenprofi"}) {
		t.Errorf("the tenth gave %v", got)
	}
	if got := ids(stickerVisit(mia, "v10", "school", 3), "stickers"); len(got) != 0 {
		t.Errorf("the eleventh gave %v", got)
	}
	if got := stickerIDs(mia); !reflect.DeepEqual(got, []string{"rechenprofi"}) {
		t.Errorf("stickers %v", got)
	}
}

func TestAVisitSentTwiceDoesNotCountTwiceTowardsASticker(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	for i := 0; i < 10; i++ {
		stickerVisit(mia, "same", "school", 3)
	}
	if got := stickerIDs(mia); len(got) != 0 {
		t.Errorf("stickers %v", got)
	}
}

func TestVisitsToMalenAndAusmalenAreRecordedAndEarnKunstwerk(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	for i := 0; i < 5; i++ {
		freeVisit(mia, "malen", fmt.Sprintf("m%d", i)).EqualJSON(`{"stickers": []}`)
		freeVisit(mia, "malen", fmt.Sprintf("m%d", i))
	}
	for i := 0; i < 4; i++ {
		freeVisit(mia, "ausmalen", fmt.Sprintf("a%d", i))
	}
	freeVisit(mia, "ausmalen", "a4").EqualJSON(`{"stickers": ["kunstwerk"]}`)
	// Free visits give and cost nothing
	state := mia.Get("/api/state")
	if state.Int("stars") != 0 || state.Int("visits") != 0 {
		t.Errorf("%s", state.Body)
	}
}

func TestOnlyFreeBuildingsTakeFreeVisits(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	assertStatus(t, freeVisit(mia, "school", "x"), 422)
	assertStatus(t, freeVisit(mia, "castle", "x"), 404)
	assertStatus(t, freeVisit(mia, "malen", ""), 422)
}

func TestAHundredStarsEarnTheSternensammler(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	buildings := []string{"school", "schreiben", "unterschiede", "farblabor", "bibliothek"}
	for i := 0; i < 10; i++ {
		stars := 10
		if buildings[i%5] == "bibliothek" {
			stars = 9
		}
		stickerVisit(mia, fmt.Sprintf("v%d", i), buildings[i%5], stars)
	}
	if hasID(stickerIDs(mia), "sternensammler") {
		t.Error("sternensammler too early")
	}
	if got := ids(stickerVisit(mia, "last", "school", 2), "stickers"); !hasID(got, "sternensammler") {
		t.Errorf("stickers %v", got)
	}
}

func hasID(list []string, item string) bool {
	for _, x := range list {
		if x == item {
			return true
		}
	}
	return false
}

func TestSixDifferentLearningBuildingsEarnTheEntdecker(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	for _, b := range []string{"school", "schreiben", "yoga", "unterschiede", "bibliothek"} {
		stickerVisit(mia, b, b, 3)
	}
	if hasID(stickerIDs(mia), "entdecker") {
		t.Error("entdecker too early")
	}
	if got := ids(stickerVisit(mia, "f", "farblabor", 3), "stickers"); !reflect.DeepEqual(got, []string{"entdecker"}) {
		t.Errorf("stickers %v", got)
	}
}

func TestTheGoalThreeDaysInARowEarnsDreiAmStueck(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	for _, d := range []string{"10", "11"} {
		apitest.SetTime(t, "2026-11-"+d+" 16:00")
		stickerVisit(mia, d+"a", "school", 3)
		stickerVisit(mia, d+"b", "school", 3)
	}
	apitest.SetTime(t, "2026-11-12 16:00")
	if got := ids(stickerVisit(mia, "12a", "school", 3), "stickers"); len(got) != 0 {
		t.Errorf("first visit: %v", got)
	}
	if got := ids(stickerVisit(mia, "12b", "school", 3), "stickers"); !reflect.DeepEqual(got, []string{"dreiamstueck"}) {
		t.Errorf("second visit: %v", got)
	}
}

func TestADayWithoutTheGoalBreaksTheRow(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	for _, d := range []string{"08", "09", "11", "12"} {
		apitest.SetTime(t, "2026-11-"+d+" 16:00")
		stickerVisit(mia, d+"a", "school", 3)
		stickerVisit(mia, d+"b", "school", 3)
	}
	if hasID(stickerIDs(mia), "dreiamstueck") {
		t.Error("dreiamstueck")
	}
}

func TestAGoalReachedStaysReachedWhenTheParentsRaiseItLater(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	for _, d := range []string{"10", "11"} {
		apitest.SetTime(t, "2026-11-"+d+" 16:00")
		stickerVisit(mia, d+"a", "school", 3)
		stickerVisit(mia, d+"b", "school", 3)
	}
	papa.Put("/api/players/2", map[string]any{"daily_goal": 3, "play_minutes": nil})
	apitest.SetTime(t, "2026-11-12 16:00")
	for _, k := range []string{"a", "b"} {
		stickerVisit(mia, k, "school", 3)
	}
	if got := ids(stickerVisit(mia, "c", "school", 3), "stickers"); !reflect.DeepEqual(got, []string{"dreiamstueck"}) {
		t.Errorf("stickers %v", got)
	}
}

func TestLoweringTheGoalLaterDoesNotMakeOldDaysCount(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	// One visit a day, with the goal at 2: no goal day
	for _, d := range []string{"09", "10", "11"} {
		apitest.SetTime(t, "2026-11-"+d+" 16:00")
		stickerVisit(mia, d, "school", 3)
	}
	apitest.SetTime(t, "2026-11-12 09:00")
	papa.Put("/api/players/2", map[string]any{"daily_goal": 1, "play_minutes": nil})
	if hasID(stickerIDs(mia), "dreiamstueck") {
		t.Error("dreiamstueck")
	}
	for _, d := range mia.Get("/api/logbook").List() {
		if d.(map[string]any)["goal_reached"] == true {
			t.Errorf("a day with the goal reached: %v", d)
		}
	}
}

func TestHistoryFromBeforeStickersCountsWhenThePageLoads(t *testing.T) {
	// Ten school visits as earlier stages recorded them: events only, no sticker given
	w := apitest.New(t)
	mia := w.As("Mia")
	for i := 0; i < 10; i++ {
		if _, err := w.DB.Exec(
			"INSERT INTO events (person_id, key, kind, building, stars, at) VALUES (2, ?, 'visit', 'school', 3, ?)",
			fmt.Sprintf("old%d", i), fmt.Sprintf("2026-10-%02dT16:00:00+02:00", 10+i)); err != nil {
			t.Fatal(err)
		}
	}
	if got := stickerIDs(mia); !reflect.DeepEqual(got, []string{"rechenprofi"}) {
		t.Errorf("stickers %v", got)
	}
}

func TestStickersAreNewUntilSeen(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	for i := 0; i < 10; i++ {
		stickerVisit(mia, fmt.Sprintf("v%d", i), "school", 3)
	}
	mia.Get("/api/stickers").EqualJSON(`[{"id": "rechenprofi", "earned_at": "2026-11-12T10:00:00+01:00", "seen": false}]`)
	mia.Post("/api/stickers/seen", map[string]any{"ids": []string{"rechenprofi", "nonsense"}}).EqualJSON(`{"ok": true}`)
	if mia.Get("/api/stickers").At(0, "seen") != true {
		t.Error("not seen")
	}
}

func TestEachChildHasTheirOwnStickers(t *testing.T) {
	w := apitest.New(t)
	for i := 0; i < 10; i++ {
		stickerVisit(w.As("Mia"), fmt.Sprintf("v%d", i), "school", 3)
	}
	if got := stickerIDs(w.As("Ben")); len(got) != 0 {
		t.Errorf("Ben's stickers %v", got)
	}
}
