package api_test

import (
	"os"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
)

// tests/test_local.py. Where Python asked /api/state or /api/players, the test routes stand in (see login_test.go).

// localBrowser is the `browser` fixture: no hub, LOCAL_MODE=1.
func localBrowser(t *testing.T) *apitest.Browser {
	t.Helper()
	w := apitest.New(t)
	t.Setenv("HUB_URL", "")
	os.Unsetenv("HUB_URL")
	t.Setenv("HUB_PUBLIC_URL", "")
	os.Unsetenv("HUB_PUBLIC_URL")
	t.Setenv("LOCAL_MODE", "1")
	browser := w.Browser()
	browser.Headers["X-Requested-With"] = "brightville"
	return browser
}

func person(answer *apitest.Response) any { return answer.JSON()["person"] }

func TestWithoutAHubNobodyPlaysUntilSomeoneIsChosen(t *testing.T) {
	browser := localBrowser(t)
	answer := browser.Get("/api/me")
	if answer.Status != 200 {
		t.Fatalf("status %d", answer.Status)
	}
	body := answer.JSON()
	if body["mode"] != "local" || body["person"] != nil || body["logout_url"] != nil || body["login_url"] != nil {
		t.Errorf("body: %s", answer.Body)
	}
	people := body["people"].([]any)
	if len(people) != 2 {
		t.Fatalf("people: %s", answer.Body)
	}
	for i, want := range []struct {
		id         float64
		name, role string
	}{{1, "Kind", "CHILD"}, {2, "Eltern", "PARENT"}} {
		got := people[i].(map[string]any)
		if got["id"] != want.id || got["name"] != want.name || got["role"] != want.role || got["color"].(string)[0] != '#' {
			t.Errorf("person %d: %v", i, got)
		}
	}
	if got := browser.Get(apitest.LoginRoute).Status; got != 401 {
		t.Errorf("a route behind the login: %d", got)
	}
}

func TestChoosingSomeoneLogsThemIn(t *testing.T) {
	browser := localBrowser(t)
	if got := browser.Post("/api/local/choose", map[string]any{"id": 1}).Status; got != 200 {
		t.Fatalf("choose: %d", got)
	}
	browser.Get("/api/me").EqualJSON(`{
		"mode": "local", "person": {"id": 1, "name": "Kind", "role": "CHILD", "color": "#ff9a3c"},
		"people": [{"id": 1, "name": "Kind", "role": "CHILD", "color": "#ff9a3c"},
		           {"id": 2, "name": "Eltern", "role": "PARENT", "color": "#4f8fe8"}],
		"login_url": null, "logout_url": null}`)
	// Python: /api/state's "stars" is 0; /api/state comes with the later tasks
	if got := browser.Get(apitest.LoginRoute).Status; got != 200 {
		t.Errorf("a route behind the login: %d", got)
	}
	browser.Post("/api/local/choose", map[string]any{"id": 2})
	if role := person(browser.Get("/api/me")).(map[string]any)["role"]; role != "PARENT" {
		t.Errorf("role %v", role)
	}
}

func TestTheChoiceIsACookieForAYearThatScriptsCannotRead(t *testing.T) {
	browser := localBrowser(t)
	answer := browser.Post("/api/local/choose", map[string]any{"id": 2})
	cookie := answer.Header.Get("Set-Cookie")
	for _, part := range []string{"bv_person=2", "Max-Age=31536000", "HttpOnly", "SameSite=Lax", "Path=/"} {
		if !contains(cookie, part) {
			t.Errorf("Set-Cookie %q lacks %s", cookie, part)
		}
	}
	answer.EqualJSON(`{"ok": true}`)
}

func contains(s, part string) bool {
	for i := 0; i+len(part) <= len(s); i++ {
		if s[i:i+len(part)] == part {
			return true
		}
	}
	return false
}

func TestChoosingSomeoneUnknownIsRefused(t *testing.T) {
	browser := localBrowser(t)
	answer := browser.Post("/api/local/choose", map[string]any{"id": 9})
	if answer.Status != 404 || answer.Code() != "unknown_person" {
		t.Errorf("%d %s", answer.Status, answer.Body)
	}
	if person(browser.Get("/api/me")) != nil {
		t.Error("somebody is logged in")
	}
}

func TestThePeopleCanBeNamed(t *testing.T) {
	browser := localBrowser(t)
	t.Setenv("LOCAL_PEOPLE", "Mia:CHILD, Ben:child ,Mama:PARENT,:CHILD,Oops:BOSS")
	var got [][2]any
	for _, p := range browser.Get("/api/me").JSON()["people"].([]any) {
		m := p.(map[string]any)
		got = append(got, [2]any{m["name"], m["role"]})
	}
	want := [][2]any{{"Mia", "CHILD"}, {"Ben", "CHILD"}, {"Mama", "PARENT"}}
	if len(got) != len(want) {
		t.Fatalf("names: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("names: %v, want %v", got, want)
		}
	}
}

func TestACookieForSomeoneNoLongerNamedIsNoLogin(t *testing.T) {
	browser := localBrowser(t)
	browser.Post("/api/local/choose", map[string]any{"id": 2})
	t.Setenv("LOCAL_PEOPLE", "Mia:CHILD")
	if person(browser.Get("/api/me")) != nil {
		t.Error("the cookie of someone no longer named logged them in")
	}
}

func TestTheLocalParentSeesTheChildren(t *testing.T) {
	browser := localBrowser(t)
	browser.Post("/api/local/choose", map[string]any{"id": 2})
	// Python: /api/players; it comes with the later tasks. The test route brings the people up to date as it does
	answer := browser.Get(apitest.PeopleRoute)
	if answer.Status != 200 {
		t.Errorf("%d %s", answer.Status, answer.Body)
	}
	answer.EqualJSON(`["Kind", "Eltern"]`)
}

func TestWithoutAHubAndWithoutLocalModeNobodyGetsIn(t *testing.T) {
	w := apitest.New(t)
	t.Setenv("HUB_URL", "")
	os.Unsetenv("HUB_URL")
	browser := w.Browser()
	browser.Headers["X-Requested-With"] = "brightville"
	for _, answer := range []*apitest.Response{
		browser.Get("/api/me"),
		browser.Get(apitest.LoginRoute), // Python: /api/state
		browser.Post("/api/local/choose", map[string]any{"id": 2}),
	} {
		if answer.Status != 503 || answer.Code() != "not_configured" {
			t.Errorf("%d %s", answer.Status, answer.Body)
		}
	}
}

func TestChoosingNeedsTheHeaderToo(t *testing.T) {
	browser := localBrowser(t)
	delete(browser.Headers, "X-Requested-With")
	answer := browser.Post("/api/local/choose", map[string]any{"id": 2})
	if answer.Status != 403 || answer.Code() != "csrf" {
		t.Errorf("%d %s", answer.Status, answer.Body)
	}
}

func TestWithAHubThereIsNoChoosing(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	answer := mia.Post("/api/local/choose", map[string]any{"id": 1})
	if answer.Status != 404 || answer.Code() != "not_found" {
		t.Errorf("%d %s", answer.Status, answer.Body)
	}
	if people := mia.Get("/api/me").JSON()["people"].([]any); len(people) != 0 {
		t.Errorf("people: %v", people)
	}
}

func TestAChoiceThatIsNoNumberIsA422(t *testing.T) {
	browser := localBrowser(t)
	for _, body := range []any{map[string]any{"id": "x"}, map[string]any{}, map[string]any{"id": nil}} {
		if got := browser.Post("/api/local/choose", body).Status; got != 422 {
			t.Errorf("body %v: %d", body, got)
		}
	}
	// Keys it doesn't know are ignored, as Pydantic does
	if got := browser.Post("/api/local/choose", map[string]any{"id": 1, "ID": 2, "more": true}).Status; got != 200 {
		t.Errorf("with unknown keys: %d", got)
	}
	if id := browser.Cookie("bv_person"); id != "1" {
		t.Errorf("cookie %q", id)
	}
}

func TestABodyThatFailsValidationIsAListLikeFastAPIs(t *testing.T) {
	browser := localBrowser(t)
	browser.Post("/api/local/choose", map[string]any{}).EqualJSON(
		`{"detail": [{"type": "missing", "loc": ["body", "id"], "msg": "Field required"}]}`)
	answer := browser.Post("/api/local/choose", map[string]any{"id": "x"})
	detail, _ := answer.Detail().([]any)
	if answer.Status != 422 || len(detail) != 1 || detail[0].(map[string]any)["loc"].([]any)[1] != "id" {
		t.Errorf("%d %s", answer.Status, answer.Body)
	}
}
