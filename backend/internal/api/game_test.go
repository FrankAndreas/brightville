package api_test

import (
	"sync"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
)

// tests/test_game.py (the test of a connection used from two threads is Python's own: the Go handlers share no connection
// between threads, and TestRequestsAtTheSameMomentAllGetAnswers runs them at once).

func TestANewPlayerStartsWithNothingAndTheUsualRules(t *testing.T) {
	w := apitest.New(t)
	w.As("Mia").Get("/api/state").EqualJSON(`{
		"stars": 0, "day": "2026-11-12", "visits": 0, "daily_goal": 2, "play_seconds": 0, "play_minutes": null,
		"savings": 0, "level": "kindergarten"}`)
}

func TestAnEarningVisitAddsStarsAndCounts(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	answer := visit(mia, "school", 7, "v1")
	assertStatus(t, answer, 200)
	if answer.Int("state", "stars") != 7 || answer.Int("state", "visits") != 1 {
		t.Errorf("%s", answer.Body)
	}
	if answer.At("goal_reached_now") != false {
		t.Errorf("goal_reached_now: %s", answer.Body)
	}
	if got := stars(mia); got != 7 {
		t.Errorf("stars %d", got)
	}
}

func TestTheSecondVisitReachesTheGoalAndOnlyThatOneSaysSo(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	visit(mia, "school", 1, "v1")
	if visit(mia, "school", 1, "v2").At("goal_reached_now") != true {
		t.Error("the second visit")
	}
	if visit(mia, "school", 1, "v3").At("goal_reached_now") != false {
		t.Error("the third visit")
	}
}

func TestAVisitNeverGivesMoreThanTheBuildingCan(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	if got := visit(mia, "school", 500, "v1").Int("state", "stars"); got != 10 {
		t.Errorf("school: %d", got)
	}
	if got := visit(mia, "yoga", 500, "v2").Int("state", "stars"); got != 19 {
		t.Errorf("yoga: %d", got)
	}
}

func TestAVisitWithoutStarsDoesNotCount(t *testing.T) {
	w := apitest.New(t)
	answer := visit(w.As("Mia"), "school", 0, "v1")
	assertStatus(t, answer, 200)
	if answer.Int("state", "stars") != 0 || answer.Int("state", "visits") != 0 {
		t.Errorf("%s", answer.Body)
	}
}

func TestAVisitSentTwiceCountsOnce(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	first := visit(mia, "school", 4, "same")
	again := visit(mia, "school", 4, "same")
	assertStatus(t, again, 200)
	apitest.EqualJSON(t, mustJSON(t, again.At("state")), string(mustJSON(t, first.At("state"))))
	if again.At("goal_reached_now") != false {
		t.Error("goal_reached_now")
	}
	if got := visit(mia, "school", 4, "other").Int("state", "stars"); got != 8 {
		t.Errorf("stars %d", got)
	}
}

func TestTwoChildrenMayUseTheSameKey(t *testing.T) {
	w := apitest.New(t)
	visit(w.As("Mia"), "school", 4, "k")
	if got := visit(w.As("Ben"), "school", 2, "k").Int("state", "stars"); got != 2 {
		t.Errorf("stars %d", got)
	}
}

func TestBadVisitsAreRefused(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	assertStatus(t, visit(mia, "castle", 3, "v"), 404)
	assertStatus(t, visit(mia, "arcade", 3, "v"), 422)
	assertStatus(t, visit(mia, "school", -1, "v"), 422)
	assertStatus(t, visit(mia, "school", 3, ""), 422)
	assertStatus(t, visit(mia, "school", 3, repeat("x", 200)), 422)
	if got := stars(mia); got != 0 {
		t.Errorf("stars %d", got)
	}
}

func repeat(s string, n int) string {
	out := ""
	for i := 0; i < n; i++ {
		out += s
	}
	return out
}

func TestPlayIsLockedUntilTheGoalIsReached(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	visit(mia, "school", 10, "v1")
	assertRefused(t, play(mia, "arcade", "p1"), 409, "locked")
	if got := stars(mia); got != 10 {
		t.Errorf("stars %d", got)
	}
}

func TestPlayNeedsTheStars(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	visit(mia, "school", 1, "v1")
	visit(mia, "school", 1, "v2")
	assertRefused(t, play(mia, "arcade", "p1"), 409, "poor")
}

func TestARoundCostsItsPriceOnceHoweverOftenItIsSent(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	visit(mia, "school", 5, "v1")
	visit(mia, "school", 5, "v2")
	for _, c := range []struct {
		key  string
		want int
	}{{"p1", 7}, {"p1", 7}, {"p2", 4}} {
		if got := play(mia, "arcade", c.key).Int("state", "stars"); got != c.want {
			t.Errorf("%s: stars %d, want %d", c.key, got, c.want)
		}
	}
}

func TestOnlyPlayBuildingsSellRounds(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	assertStatus(t, play(mia, "school", "p"), 422)
	assertStatus(t, play(mia, "castle", "p"), 404)
}

func TestAFreeBuildingNeitherEarnsNorSells(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	for _, building := range []string{"ausmalen", "malen"} {
		if got := visit(mia, building, 5, "v-"+building).Code(); got != "wrong_kind" {
			t.Errorf("visit %s: %q", building, got)
		}
		if got := play(mia, building, "p-"+building).Code(); got != "wrong_kind" {
			t.Errorf("play %s: %q", building, got)
		}
	}
	state := mia.Get("/api/state")
	if state.Int("stars") != 0 || state.Int("visits") != 0 {
		t.Errorf("%s", state.Body)
	}
}

func TestPlayTimeAddsUpAndEndsPlayWhenTheLimitIsReached(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	visit(mia, "school", 10, "v1")
	visit(mia, "school", 10, "v2")
	papa.Put("/api/players/2", map[string]any{"daily_goal": 2, "play_minutes": 5, "stars": 20})
	if got := mia.Post("/api/playtime", map[string]any{"seconds": 200}).Int("play_seconds"); got != 200 {
		t.Errorf("play_seconds %d", got)
	}
	assertStatus(t, play(mia, "arcade", "p1"), 200)
	if got := mia.Post("/api/playtime", map[string]any{"seconds": 100}).Int("play_seconds"); got != 300 {
		t.Errorf("play_seconds %d", got)
	}
	assertRefused(t, play(mia, "arcade", "p2"), 409, "time_up")
	if got := stars(mia); got != 17 {
		t.Errorf("stars %d", got)
	}
}

func TestPlayTimeReportsAreBounded(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	assertStatus(t, mia.Post("/api/playtime", map[string]any{"seconds": 0}), 422)
	assertStatus(t, mia.Post("/api/playtime", map[string]any{"seconds": 100000}), 422)
}

func TestANewDayStartsTheVisitsAndThePlayTimeOverAndKeepsTheStars(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	visit(mia, "school", 5, "v1")
	visit(mia, "school", 5, "v2")
	mia.Post("/api/playtime", map[string]any{"seconds": 60})
	apitest.SetTime(t, "2026-11-13 00:01")
	mia.Get("/api/state").EqualJSON(`{
		"stars": 10, "day": "2026-11-13", "visits": 0, "daily_goal": 2, "play_seconds": 0, "play_minutes": null,
		"savings": 0, "level": "kindergarten"}`)
	assertRefused(t, play(mia, "arcade", "p1"), 409, "locked")
	if got := visit(mia, "school", 1, "v3").Int("state", "visits"); got != 1 {
		t.Errorf("visits %d", got)
	}
}

func TestTheDayIsTheOneAtHomeNotUTC(t *testing.T) {
	w := apitest.New(t)
	apitest.SetTime(t, "2026-11-13 00:30")
	if got := w.As("Mia").Get("/api/state").At("day"); got != "2026-11-13" {
		t.Errorf("day %v", got)
	}
}

func TestEachPersonHasTheirOwnStars(t *testing.T) {
	w := apitest.New(t)
	visit(w.As("Mia"), "school", 6, "v1")
	if got := stars(w.As("Ben")); got != 0 {
		t.Errorf("Ben's stars %d", got)
	}
}

func TestARoundBoughtYesterdayIsNotFreeToday(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	visit(mia, "school", 5, "v1")
	visit(mia, "school", 5, "v2")
	assertStatus(t, play(mia, "arcade", "p1"), 200)
	apitest.SetTime(t, "2026-11-13 08:00")
	assertRefused(t, play(mia, "arcade", "p1"), 409, "locked")
}

func TestTheNewBuildingsEarnAndSellLikeTheOld(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	if got := visit(mia, "unterschiede", 50, "u1").Int("state", "stars"); got != 10 {
		t.Errorf("stars %d", got)
	}
	visit(mia, "school", 1, "v2")
	for _, building := range []string{"schlange", "bonbonjagd"} {
		assertStatus(t, play(mia, building, "p-"+building), 200)
	}
	if got := stars(mia); got != 11-6 {
		t.Errorf("stars %d", got)
	}
}

func TestRequestsAtTheSameMomentAllGetAnswers(t *testing.T) {
	// Leaving a play building sends the play time and asks for the Stars at once
	w := apitest.New(t)
	mia := w.As("Mia")
	visit(mia, "school", 1, "v1")
	var wg sync.WaitGroup
	workers := make(chan struct{}, 8)
	codes := make([]int, 80)
	for i := range codes {
		wg.Add(1)
		workers <- struct{}{}
		go func() {
			defer func() { <-workers; wg.Done() }()
			if i%2 == 1 {
				codes[i] = mia.Post("/api/playtime", map[string]any{"seconds": 1}).Status
			} else {
				codes[i] = mia.Get("/api/state").Status
			}
		}()
	}
	wg.Wait()
	for i, code := range codes {
		if code != 200 {
			t.Errorf("request %d: %d", i, code)
		}
	}
	if got := mia.Get("/api/state").Int("play_seconds"); got != 40 {
		t.Errorf("play_seconds %d", got)
	}
}

func TestTheLibraryAndTheColourLabEarnUpToWhatTheyGive(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	if got := visit(mia, "bibliothek", 50, "b1").Int("state", "stars"); got != 9 {
		t.Errorf("stars %d", got)
	}
	if got := visit(mia, "farblabor", 50, "f1").Int("state", "stars"); got != 19 {
		t.Errorf("stars %d", got)
	}
}
