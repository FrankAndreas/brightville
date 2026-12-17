package api_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/frankandreas/family-hub/go/hub"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
	"github.com/frankandreas/brightville/backend-go/internal/auth"
)

// tests/test_parents.py.

func TestChildrenCannotSeeOrChangeTheSettings(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	answer := mia.Get("/api/players")
	if answer.Status != 403 || answer.Code() != "parents_only" {
		t.Errorf("%d %s", answer.Status, answer.Body)
	}
	if got := mia.Put("/api/players/2", map[string]any{"daily_goal": 1, "play_minutes": nil, "stars": 999}).Status; got != 403 {
		t.Errorf("PUT: %d", got)
	}
}

func TestAParentSeesEveryoneWhoMayPlayChildrenFirst(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	mia.Post("/api/visits", map[string]any{"building": "school", "stars": 4, "key": "v"})
	answer := papa.Get("/api/players")
	if got := answer.Names(); strings.Join(got, ",") != "Ben,Mia,Papa" {
		t.Errorf("names: %v", got)
	}
	apitest.EqualJSON(t, mustJSON(t, answer.List()[1]), `{
		"id": 2, "name": "Mia", "role": "CHILD", "color": "#ff66aa", "stars": 4, "day": "2026-11-12", "visits": 1,
		"daily_goal": 2, "play_seconds": 0, "play_minutes": null, "savings": 0, "level": "kindergarten",
		"owned": [], "furniture": []}`)
}

func TestAParentSetsTheGoalThePlayTimeAndTheStars(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	answer := papa.Put("/api/players/2", map[string]any{"daily_goal": 1, "play_minutes": 20, "stars": 12})
	if answer.Status != 200 {
		t.Fatalf("%d %s", answer.Status, answer.Body)
	}
	mia.Get("/api/state").EqualJSON(`{
		"stars": 12, "day": "2026-11-12", "visits": 0, "daily_goal": 1, "play_seconds": 0, "play_minutes": 20,
		"savings": 0, "level": "kindergarten"}`)
	mia.Post("/api/visits", map[string]any{"building": "school", "stars": 1, "key": "v"})
	if got := mia.Post("/api/plays", map[string]any{"building": "arcade", "key": "p"}).Status; got != 200 {
		t.Errorf("play: %d", got)
	}
}

func TestTheGoalReachedFlagFollowsTheChildsOwnGoal(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	papa.Put("/api/players/2", map[string]any{"daily_goal": 1, "play_minutes": nil, "stars": 0})
	answer := mia.Post("/api/visits", map[string]any{"building": "school", "stars": 1, "key": "v"})
	if answer.JSON()["goal_reached_now"] != true {
		t.Errorf("%s", answer.Body)
	}
}

func TestAParentMayLeaveTheStarsAlone(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	papa.Get("/api/players")
	mia.Post("/api/visits", map[string]any{"building": "school", "stars": 6, "key": "v"})
	answer := papa.Put("/api/players/2", map[string]any{"daily_goal": 3, "play_minutes": 10})
	if answer.Status != 200 {
		t.Fatalf("%d %s", answer.Status, answer.Body)
	}
	state := mia.Get("/api/state").JSON()
	if state["stars"] != float64(6) || state["daily_goal"] != float64(3) {
		t.Errorf("%v", state)
	}
}

func TestSettingsOutOfRangeAreRefused(t *testing.T) {
	w := apitest.New(t)
	papa := w.As("Papa")
	for _, body := range []map[string]any{
		{"daily_goal": 0, "play_minutes": nil, "stars": 0},
		{"daily_goal": 6, "play_minutes": nil, "stars": 0},
		{"daily_goal": 2, "play_minutes": 4, "stars": 0},
		{"daily_goal": 2, "play_minutes": 181, "stars": 0},
		{"daily_goal": 2, "play_minutes": nil, "stars": -1},
		{"daily_goal": 2, "play_minutes": nil, "stars": 10000},
	} {
		if got := papa.Put("/api/players/2", body).Status; got != 422 {
			t.Errorf("%v: %d", body, got)
		}
	}
}

func TestSomeoneUnknownCannotBeSet(t *testing.T) {
	w := apitest.New(t)
	papa := w.As("Papa")
	if got := papa.Put("/api/players/77", map[string]any{"daily_goal": 2, "play_minutes": nil, "stars": 5}).Status; got != 404 {
		t.Errorf("status %d", got)
	}
}

func TestSomeoneWhoLeftIsHiddenAndKeepsTheirStars(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	mia.Post("/api/visits", map[string]any{"building": "school", "stars": 4, "key": "v"})
	w.Hub.RemoveAccess("Mia")
	if got := strings.Join(papa.Get("/api/players").Names(), ","); got != "Ben,Papa" {
		t.Errorf("names %s", got)
	}
	if got := papa.Put("/api/players/2", map[string]any{"daily_goal": 2, "play_minutes": nil, "stars": 5}).Status; got != 404 {
		t.Errorf("status %d", got)
	}
	w.Hub.GiveAccess("Mia")
	if got := papa.Get("/api/players").List()[1].(map[string]any)["stars"]; got != float64(4) {
		t.Errorf("stars %v", got)
	}
}

func TestTheParentsPageAsksTheHubForItsPeopleOnceAMinute(t *testing.T) {
	w := apitest.New(t)
	papa := w.As("Papa")
	asked := 0
	w.Client.Transport = func(path string, headers map[string]string) (int, []byte, error) {
		if strings.Contains(path, "/people") {
			asked++
		}
		return w.Hub.Transport(path, headers)
	}
	now := time.Unix(1000, 0)
	w.Auth.Now = func() time.Time { return now }
	papa.Get("/api/players")
	papa.Get("/api/players/2/diary")
	papa.Put("/api/players/2", map[string]any{"daily_goal": 2, "play_minutes": nil, "stars": 5})
	if asked != 1 {
		t.Fatalf("the hub was asked %d times", asked)
	}
	now = now.Add(auth.PeopleSeconds * time.Second)
	papa.Get("/api/players")
	if asked != 2 {
		t.Errorf("the hub was asked %d times after a minute", asked)
	}
}

func TestWhileTheHubDoesNotAnswerTheParentsSeeThePeopleAsLastKnown(t *testing.T) {
	w := apitest.New(t)
	papa := w.As("Papa")
	if got := len(papa.Get("/api/players").List()); got != 3 {
		t.Fatalf("%d people", got)
	}
	w.Auth.Forget()
	// Papa's login still counts (the hub client's grace), but the list of people can't be asked for
	w.Client.Transport = func(path string, headers map[string]string) (int, []byte, error) {
		if !strings.Contains(path, "/session") {
			return 0, nil, hub.ErrUnavailable
		}
		return w.Hub.Transport(path, headers)
	}
	answer := papa.Get("/api/players")
	if answer.Status != http.StatusOK {
		t.Errorf("%d %s", answer.Status, answer.Body)
	}
	if got := strings.Join(answer.Names(), ","); got != "Ben,Mia,Papa" {
		t.Errorf("names %s", got)
	}
}

func TestAChildMadeParentInTheHubGetsIn(t *testing.T) {
	w := apitest.New(t)
	w.Hub.SetRole("Mia", "PARENT")
	if got := w.As("Mia").Get("/api/players").Status; got != 200 {
		t.Errorf("status %d", got)
	}
}
