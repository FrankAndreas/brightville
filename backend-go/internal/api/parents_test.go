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

// The access rules of tests/test_parents.py that need no route of the later tasks, on the test routes: /api/players
// (listing, settings, stars) comes with task 2, and so do test_a_parent_sees_everyone_who_may_play_children_first,
// test_a_parent_sets_the_goal_the_play_time_and_the_stars, test_the_goal_reached_flag_follows_the_childs_own_goal,
// test_a_parent_may_leave_the_stars_alone, test_settings_out_of_range_are_refused,
// test_someone_unknown_cannot_be_set and test_someone_who_left_is_hidden_and_keeps_their_stars.

func TestChildrenCannotSeeOrChangeTheSettings(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	answer := mia.Get(apitest.PeopleRoute)
	if answer.Status != 403 || answer.Code() != "parents_only" {
		t.Errorf("%d %s", answer.Status, answer.Body)
	}
	if got := mia.Put(apitest.PeopleRoute, map[string]any{"daily_goal": 1, "play_minutes": nil, "stars": 999}).Status; got != 403 {
		t.Errorf("PUT: %d", got)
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
	papa.Get(apitest.PeopleRoute)
	papa.Get(apitest.PeopleRoute)
	papa.Put(apitest.PeopleRoute, map[string]any{"daily_goal": 2, "play_minutes": nil, "stars": 5})
	if asked != 1 {
		t.Fatalf("the hub was asked %d times", asked)
	}
	now = now.Add(auth.PeopleSeconds * time.Second)
	papa.Get(apitest.PeopleRoute)
	if asked != 2 {
		t.Errorf("the hub was asked %d times after a minute", asked)
	}
}

func TestWhileTheHubDoesNotAnswerTheParentsSeeThePeopleAsLastKnown(t *testing.T) {
	w := apitest.New(t)
	papa := w.As("Papa")
	papa.Get(apitest.PeopleRoute).EqualJSON(`["Ben", "Mia", "Papa"]`)
	w.Auth.Forget()
	// Papa's login still counts (the hub client's grace), but the list of people can't be asked for
	w.Client.Transport = func(path string, headers map[string]string) (int, []byte, error) {
		if !strings.Contains(path, "/session") {
			return 0, nil, hub.ErrUnavailable
		}
		return w.Hub.Transport(path, headers)
	}
	answer := papa.Get(apitest.PeopleRoute)
	if answer.Status != http.StatusOK {
		t.Errorf("%d %s", answer.Status, answer.Body)
	}
	answer.EqualJSON(`["Ben", "Mia", "Papa"]`)
}

func TestAChildMadeParentInTheHubGetsIn(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	mia.Get("/api/me")
	w.Hub.SetRole("Mia", "PARENT")
	if got := w.As("Mia").Get(apitest.PeopleRoute).Status; got != 200 {
		t.Errorf("status %d", got)
	}
	_ = mia
}
