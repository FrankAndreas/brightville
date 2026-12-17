package api_test

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
)

// Not in Python's tests: the shapes the request models of main.py allow and refuse, and what the Go side has to do by hand.

func TestAPlayersBodyNeedsItsGoalAndItsPlayTimeButMayLeaveTheRestOutOrNull(t *testing.T) {
	w := apitest.New(t)
	papa := w.As("Papa")
	papa.Get("/api/players")
	// play_minutes has no default in Python: it must be there, and may be null
	papa.Put("/api/players/2", map[string]any{"daily_goal": 2}).EqualJSON(
		`{"detail": [{"type": "missing", "loc": ["body", "play_minutes"], "msg": "Field required"}]}`)
	papa.Put("/api/players/2", map[string]any{"play_minutes": nil}).EqualJSON(
		`{"detail": [{"type": "missing", "loc": ["body", "daily_goal"], "msg": "Field required"}]}`)
	assertStatus(t, papa.Put("/api/players/2", map[string]any{"daily_goal": 2, "play_minutes": nil, "stars": nil, "level": nil}), 200)
	assertStatus(t, papa.Put("/api/players/2", map[string]any{"daily_goal": 2, "play_minutes": 5, "unknown": 1}), 200)
	assertStatus(t, papa.Put("/api/players/2", map[string]any{"daily_goal": 2, "play_minutes": "20"}), 422)
	assertStatus(t, papa.Put("/api/players/x", map[string]any{"daily_goal": 2, "play_minutes": nil}), 422)
}

func TestARepeatedKeyInABodyTheLastValueCounts(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	req := rawRequest(t, "POST", "/api/visits", `{"building": "school", "stars": 9, "key": "k", "stars": 4}`, mia)
	if got := mia.Send(req).Int("state", "stars"); got != 4 {
		t.Errorf("stars %d", got)
	}
	// Keys it doesn't know are ignored, as Pydantic does
	req = rawRequest(t, "POST", "/api/visits", `{"building": "school", "stars": 2, "key": "j", "Stars": 9, "more": {}}`, mia)
	if got := mia.Send(req).Int("state", "stars"); got != 6 {
		t.Errorf("stars %d", got)
	}
}

func TestTheLookTakesNoOtherKeysAndEveryOneOfItsOwn(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	assertStatus(t, mia.Put("/api/look", map[string]any{"look": lookWith(map[string]any{"Extra": 1})}), 422)
	assertStatus(t, mia.Put("/api/look", map[string]any{"look": map[string]any{"body": "#4f8fe8"}}), 422)
	assertStatus(t, mia.Put("/api/look", map[string]any{"look": lookWith(map[string]any{"hair": 5})}), 422)
	assertStatus(t, mia.Put("/api/look", map[string]any{}), 422)
	// A body that only has what it has is still fine, in any order
	req := rawRequest(t, "PUT", "/api/look", `{"look": {"glasses": "star", "hairColor": "#222222", "hair": "none", "body": "#ff9a3c"}}`, mia)
	assertStatus(t, mia.Send(req), 200)
	var stored string
	if err := w.DB.QueryRow("SELECT look FROM looks WHERE person_id = 2").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	// Stored in the order of the fields of the model, as Python's model_dump gives them
	if want := `{"body": "#ff9a3c", "hair": "none", "hairColor": "#222222", "glasses": "star"}`; stored != want {
		t.Errorf("stored %s", stored)
	}
}

func TestAWornBodyHasAtMostEightEntriesAndARoomTen(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	many := func(n int) map[string]any {
		m := map[string]any{}
		for i := 0; i < n; i++ {
			m[strings.Repeat("k", i+1)] = nil
		}
		return m
	}
	assertStatus(t, mia.Put("/api/worn", map[string]any{"worn": many(8)}), 200)
	assertStatus(t, mia.Put("/api/worn", map[string]any{"worn": many(9)}), 422)
	assertStatus(t, mia.Put("/api/room/placed", map[string]any{"placed": many(10)}), 200)
	assertStatus(t, mia.Put("/api/room/placed", map[string]any{"placed": many(11)}), 422)
	assertStatus(t, mia.Put("/api/worn", map[string]any{"worn": []string{"a"}}), 422)
	assertStatus(t, mia.Put("/api/worn", map[string]any{"worn": map[string]any{"neck": 5}}), 422)
	assertStatus(t, mia.Put("/api/worn", map[string]any{"worn": nil}), 422)
}

func TestAKeyTooLongIsNamedInTheAnswer(t *testing.T) {
	w := apitest.New(t)
	answer := w.As("Mia").Put("/api/worn", map[string]any{"worn": map[string]any{strings.Repeat("n", 41): nil}})
	assertStatus(t, answer, 422)
	if got := answer.At("detail", 0, "loc"); !reflect.DeepEqual(got, []any{"body", "worn", strings.Repeat("n", 41)}) {
		t.Errorf("loc %v: %s", got, answer.Body)
	}
}

func TestSeenTakesAtMostAHundredIds(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	ids := make([]string, 100)
	assertStatus(t, mia.Post("/api/stickers/seen", map[string]any{"ids": ids}), 200)
	assertStatus(t, mia.Post("/api/stickers/seen", map[string]any{"ids": make([]string, 101)}), 422)
	assertStatus(t, mia.Post("/api/stickers/seen", map[string]any{}), 422)
}

func TestTheLogbookQueryWantsADayAndDaysInRange(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	for _, query := range []string{"days=32", "days=x", "before=2026-1-3", "before=2026-11-03x", "before=%0A2026-11-03"} {
		if got := mia.Get("/api/logbook?" + query).Status; got != 422 {
			t.Errorf("%s: %d", query, got)
		}
	}
	for _, query := range []string{"days=1", "days=31", "before=2026-11-03", "before=2026-11-03&days=7"} {
		if got := mia.Get("/api/logbook?" + query).Status; got != 200 {
			t.Errorf("%s: %d", query, got)
		}
	}
}

func TestEverythingBehindTheLoginAsksForIt(t *testing.T) {
	w := apitest.New(t)
	anyone := w.Browser()
	anyone.Headers["X-Requested-With"] = "brightville"
	for _, r := range []struct{ method, path string }{
		{"GET", "/api/state"}, {"POST", "/api/visits"}, {"POST", "/api/free-visits"}, {"GET", "/api/stickers"},
		{"POST", "/api/stickers/seen"}, {"GET", "/api/logbook"}, {"POST", "/api/plays"}, {"POST", "/api/playtime"},
		{"GET", "/api/players"}, {"PUT", "/api/players/2"}, {"GET", "/api/players/2/diary"}, {"GET", "/api/wardrobe"},
		{"PUT", "/api/look"}, {"PUT", "/api/worn"}, {"POST", "/api/shop/buy"}, {"GET", "/api/room"},
		{"PUT", "/api/room/placed"}, {"POST", "/api/moebel/buy"},
	} {
		// Without a body: the login is asked before the body is
		answer := anyone.Do(r.method, r.path, nil)
		if answer.Status != 401 || answer.Code() != "not_logged_in" {
			t.Errorf("%s %s: %d %s", r.method, r.path, answer.Status, answer.Body)
		}
	}
	// And the parents' routes are for parents
	mia := w.As("Mia")
	for _, path := range []string{"/api/players", "/api/players/2/diary"} {
		assertRefused(t, mia.Get(path), 403, "parents_only")
	}
}

// A change that has begun is finished when the client hangs up.
func TestAChangeIsFinishedWhenTheClientHangsUp(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	learn(mia, "d")
	setMoney(t, w, 500, 0, 2)
	hungUp, hangUp := context.WithCancel(context.Background())
	hangUp()
	send := func(b *apitest.Browser, method, path, body string) {
		t.Helper()
		answer := b.Send(rawRequest(t, method, path, body, b).WithContext(hungUp))
		if answer.Status != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, answer.Status, answer.Body)
		}
	}
	send(mia, "POST", "/api/visits", `{"building": "bibliothek", "stars": 9, "key": "late"}`)
	send(mia, "POST", "/api/playtime", `{"seconds": 30}`)
	send(mia, "POST", "/api/plays", `{"building": "arcade", "key": "p"}`)
	send(mia, "POST", "/api/stickers/seen", `{"ids": ["rechenprofi"]}`)
	send(mia, "PUT", "/api/look", `{"look": {"body": "#4f8fe8", "hair": "buns", "hairColor": "#6b3b1f", "glasses": "round"}}`)
	send(mia, "POST", "/api/shop/buy", `{"item": "schal", "key": "b"}`)
	send(mia, "PUT", "/api/worn", `{"worn": {"neck": null}}`)
	send(papa, "PUT", "/api/players/2", `{"daily_goal": 3, "play_minutes": 20, "stars": 77}`)
	state := mia.Get("/api/state")
	if state.Int("stars") != 77 || state.Int("play_seconds") != 30 || state.Int("daily_goal") != 3 || state.Int("visits") != 3 {
		t.Errorf("state %s", state.Body)
	}
	if got := owned(mia); !reflect.DeepEqual(got, []string{"schal"}) {
		t.Errorf("owned %v", got)
	}
	mia.Get("/api/wardrobe").EqualJSON(`{"look": {"body": "#4f8fe8", "hair": "buns", "hairColor": "#6b3b1f", "glasses": "round"},
		"worn": {}, "owned": [{"id": "schal", "how": "bought", "got_at": "2026-11-12T10:00:00+01:00"}], "bought_today": true}`)
}

// Pydantic's extra="forbid" knows no case folding: "Body" is another key than "body".
func TestTheLookRefusesAKeyThatDiffersOnlyInCase(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	req := rawRequest(t, "PUT", "/api/look",
		`{"look": {"Body": "#4f8fe8", "hair": "buns", "hairColor": "#6b3b1f", "glasses": "round"}}`, mia)
	assertStatus(t, mia.Send(req), 422)
}

// Pydantic takes null only where the type is Optional: of the bodies of the first routes that is the rules' stars, level and
// play_minutes, and nowhere else.
func TestNullIsOnlyTakenWhereTheModelIsOptional(t *testing.T) {
	w := apitest.New(t)
	papa, mia := w.As("Papa"), w.As("Mia")
	for body, want := range map[string]int{
		`{"daily_goal": null, "play_minutes": null}`:                422,
		`{"daily_goal": 2, "play_minutes": null, "stars": null}`:    200,
		`{"daily_goal": 2, "play_minutes": null, "level": null}`:    200,
		`{"daily_goal": 2, "play_minutes": null, "stars": 5}`:       200,
		`{"daily_goal": 2, "play_minutes": null, "level": "other"}`: 422,
		`{"daily_goal": 2, "play_minutes": null, "stars": "5"}`:     422,
	} {
		if got := papa.Send(rawRequest(t, "PUT", "/api/players/2", body, papa)).Status; got != want {
			t.Errorf("%s: %d, want %d", body, got, want)
		}
	}
	for _, c := range []struct{ path, body string }{
		{"/api/visits", `{"building": "school", "stars": null, "key": "a"}`},
		{"/api/visits", `{"building": null, "stars": 1, "key": "a"}`},
		{"/api/visits", `{"building": "school", "stars": 1, "key": null}`},
		{"/api/plays", `{"building": "arcade", "key": null}`},
		{"/api/playtime", `{"seconds": null}`},
		{"/api/stickers/seen", `{"ids": null}`},
		{"/api/stickers/seen", `{"ids": [null]}`},
		{"/api/shop/buy", `{"item": null, "key": "a"}`},
		{"/api/moebel/buy", `{"item": "kaktus", "key": null}`},
		{"/api/look", `{"look": null}`},
		{"/api/worn", `{"worn": null}`},
		{"/api/room/placed", `{"placed": null}`},
	} {
		if got := mia.Send(rawRequest(t, "POST", c.path, c.body, mia)).Status; got != 422 {
			if c.path == "/api/look" || c.path == "/api/worn" || c.path == "/api/room/placed" {
				got = mia.Send(rawRequest(t, "PUT", c.path, c.body, mia)).Status
			}
			if got != 422 {
				t.Errorf("%s %s: %d, want 422", c.path, c.body, got)
			}
		}
	}
}
