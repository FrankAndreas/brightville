package api_test

import (
	"testing"
	"time"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
	"github.com/frankandreas/brightville/backend-go/internal/game"
)

// tests/test_cooldown.py: the cool-down between earning visits. (Its test that paintings are read two at a time is the
// upload gate's, tested with the edge; every earning building has a pace: the shared package's tests.)

// withCooldown is the `cooldown` fixture: the cool-down is on again, which apitest.New turns off.
func withCooldown(t *testing.T) *apitest.World {
	t.Helper()
	w := apitest.New(t)
	t.Cleanup(game.SetCooldown(true))
	return w
}

func coolVisit(b *apitest.Browser, key, building string, stars int) *apitest.Response {
	return visit(b, building, stars, key)
}

func atSeconds(t *testing.T, seconds int) {
	t.Helper()
	zone, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		t.Fatal(err)
	}
	apitest.SetMoment(t, time.Date(2026, 11, 12, 10, 0, seconds, 0, zone))
}

func TestAVisitSoonerThanItsStarsTakeWaitsAndThenCounts(t *testing.T) {
	w := withCooldown(t)
	mia := w.As("Mia")
	apitest.SetTime(t, "2026-11-12 10:00")
	assertStatus(t, coolVisit(mia, "a", "school", 10), 200)
	// School: 2 s per Star, so ten Stars need 20 s after the visit before
	apitest.SetTime(t, "2026-11-12 10:00")
	answer := coolVisit(mia, "b", "school", 10)
	assertStatus(t, answer, 409)
	answer.EqualJSON(`{"detail": {"code": "too_soon", "retry_after": 20}}`)
	if got := stars(mia); got != 10 {
		t.Errorf("stars %d", got)
	}
	// Sent again later under the same key, as the page does: it counts once
	apitest.SetTime(t, "2026-11-12 10:01")
	assertStatus(t, coolVisit(mia, "b", "school", 10), 200)
	if got := coolVisit(mia, "b", "school", 10).Int("state", "stars"); got != 20 {
		t.Errorf("stars %d", got)
	}
}

func TestTheWaitFollowsTheStarsAndTheBuilding(t *testing.T) {
	w := withCooldown(t)
	mia := w.As("Mia")
	apitest.SetTime(t, "2026-11-12 10:00")
	coolVisit(mia, "a", "school", 10)
	// 30 s later: a short visit of 3 Stars fits (6 s); a full Tanzsaal of 10 Stars (40 s) doesn't
	atSeconds(t, 30)
	coolVisit(mia, "t", "tanzsaal", 10).EqualJSON(`{"detail": {"code": "too_soon", "retry_after": 10}}`)
	assertStatus(t, coolVisit(mia, "s", "school", 3), 200)
}

func TestSpeakingAtOberstufeHasItsOwnPace(t *testing.T) {
	w := withCooldown(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	assertStatus(t, papa.Put("/api/players/2", map[string]any{"daily_goal": 1, "play_minutes": nil, "level": "oberstufe"}), 200)
	apitest.SetTime(t, "2026-11-12 10:00")
	coolVisit(mia, "a", "school", 10)
	// 15 Stars at 2 s each need 30 s (her rhythm keeps 3 s per Star)
	atSeconds(t, 25)
	coolVisit(mia, "t", "trommelhaus", 15).EqualJSON(`{"detail": {"code": "too_soon", "retry_after": 5}}`)
	atSeconds(t, 31)
	assertStatus(t, coolVisit(mia, "t", "trommelhaus", 15), 200)
	if got := w.Shared.Buildings["trommelhaus"].MinSecondsPerStar; got != 3 {
		t.Errorf("her pace %v", got)
	}
}

func TestChildrenHaveTheirOwnCoolDown(t *testing.T) {
	w := withCooldown(t)
	apitest.SetTime(t, "2026-11-12 10:00")
	assertStatus(t, coolVisit(w.As("Mia"), "a", "school", 10), 200)
	assertStatus(t, coolVisit(w.As("Ben"), "a", "school", 10), 200)
}

func TestAKeyFromAnotherDayBuysNothingAndErasesNothing(t *testing.T) {
	w := withCooldown(t)
	mia := w.As("Mia")
	apitest.SetTime(t, "2026-11-11 10:00")
	coolVisit(mia, "old", "school", 10)
	// Today's goal reached, with Stars enough: only the old key stands in the way
	apitest.SetTime(t, "2026-11-12 10:00")
	coolVisit(mia, "x", "school", 10)
	apitest.SetTime(t, "2026-11-12 10:30")
	coolVisit(mia, "y", "school", 10)
	assertRefused(t, play(mia, "arcade", "old"), 409, "key_used")
	var kind, building string
	if err := w.DB.QueryRow("SELECT kind, building FROM events WHERE person_id = 2 AND key = 'old'").Scan(&kind, &building); err != nil {
		t.Fatal(err)
	}
	if kind != "visit" || building != "school" {
		t.Errorf("kept %s %s", kind, building)
	}
}
