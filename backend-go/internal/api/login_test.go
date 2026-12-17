package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
)

// tests/test_login.py.

func TestHealthNeedsNoLogin(t *testing.T) {
	w := apitest.New(t)
	w.Browser().Get("/health").EqualJSON(`{"status":"ok"}`)
}

func TestWithoutALoginTheAnswerSaysWhereToLogIn(t *testing.T) {
	w := apitest.New(t)
	answer := w.Browser().Get("/api/me")
	if answer.Status != 401 {
		t.Fatalf("status %d", answer.Status)
	}
	apitest.EqualJSON(t, answer.Body,
		`{"detail": {"code": "not_logged_in", "login_url": "https://home.local.example/?next="}}`)
}

func TestAMadeUpCookieIsNoLogin(t *testing.T) {
	w := apitest.New(t)
	if got := w.As("Nobody").Get("/api/me").Status; got != 401 {
		t.Errorf("status %d", got)
	}
}

func TestMeSaysWhoIsLoggedIn(t *testing.T) {
	w := apitest.New(t)
	answer := w.As("Mia").Get("/api/me")
	if answer.Status != 200 {
		t.Fatalf("status %d: %s", answer.Status, answer.Body)
	}
	answer.EqualJSON(`{
		"mode": "hub",
		"person": {"id": 2, "name": "Mia", "role": "CHILD", "color": "#ff66aa"},
		"people": [],
		"login_url": "https://home.local.example/?next=",
		"logout_url": "https://home.local.example/logout?next="
	}`)
}

func TestABearerTokenLogsInToo(t *testing.T) {
	w := apitest.New(t)
	answer := w.Browser().Get("/api/me", apitest.Headers{"Authorization": "Bearer tok-Mia"})
	person, _ := answer.JSON()["person"].(map[string]any)
	if person["name"] != "Mia" {
		t.Errorf("person: %s", answer.Body)
	}
}

func TestSomeoneWithoutAccessIsToldSo(t *testing.T) {
	w := apitest.New(t)
	w.Hub.RemoveAccess("Mia")
	answer := w.As("Mia").Get("/api/me")
	if answer.Status != 403 || answer.Code() != "no_access" {
		t.Errorf("%d %s", answer.Status, answer.Body)
	}
}

func TestNobodyGetsInWhileTheHubIsDown(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	w.Hub.Down(true)
	w.Client.Forget(nil)
	answer := mia.Get("/api/state")
	if answer.Status != 503 || answer.Code() != "hub_unavailable" {
		t.Errorf("%d %s", answer.Status, answer.Body)
	}
}

func TestRequestsFromOutsideAreRefused(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	outside := apitest.Headers{"Cf-Connecting-Ip": "203.0.113.9"}
	answer := mia.Get("/api/me", outside)
	if answer.Status != 403 || answer.Code() != "home_only" {
		t.Errorf("%d %s", answer.Status, answer.Body)
	}
	// The body is as Python's, byte for byte
	if string(answer.Body) != `{"detail":{"code":"home_only"}}` {
		t.Errorf("body %s", answer.Body)
	}
	if got := mia.Get("/health", outside).Status; got != 403 {
		t.Errorf("/health from outside: %d", got)
	}
}

func TestAChangeNeedsTheHeaderAnotherSiteCannotSend(t *testing.T) {
	w := apitest.New(t)
	browser := w.Browser()
	browser.SetCookie("hub_session", "tok-Mia")
	answer := browser.Post("/api/visits", map[string]any{"building": "school", "stars": 3, "key": "a"})
	if answer.Status != 403 || answer.Code() != "csrf" {
		t.Errorf("%d %s", answer.Status, answer.Body)
	}
	if got := browser.Post("/api/visits", map[string]any{"building": "school", "stars": 3, "key": "a"},
		apitest.CSRF).Status; got != 200 {
		t.Errorf("with the header: %d", got)
	}
}

func TestALoginInItsLastWeekAsksToBeRenewed(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	if _, there := mia.Get("/api/me").Header["X-Hub-Renew"]; there {
		t.Error("X-Hub-Renew without a reason")
	}
	w.Hub.Renewing("Mia")
	w.Client.Forget(nil)
	if got := mia.Get("/api/me").Header.Get("X-Hub-Renew"); got != "1" {
		t.Errorf("X-Hub-Renew = %q", got)
	}
	// On a route behind the login, too; an answer that is an error doesn't ask
	if got := mia.Get("/api/state").Header.Get("X-Hub-Renew"); got != "1" {
		t.Errorf("X-Hub-Renew on a route = %q", got)
	}
}

func TestANewNameOrRoleInTheHubShowsAtOnce(t *testing.T) {
	w := apitest.New(t)
	w.As("Mia").Get("/api/me")
	w.Hub.Rename("Mia", "Maya")
	answer := w.As("Maya").Get("/api/me")
	person, _ := answer.JSON()["person"].(map[string]any)
	if person["name"] != "Maya" {
		t.Errorf("person: %s", answer.Body)
	}
}

func TestEveryChangeNeedsTheHeader(t *testing.T) {
	for _, c := range []struct {
		method, path string
		body         map[string]any
	}{
		{"POST", "/api/plays", map[string]any{"building": "arcade", "key": "p"}},
		{"POST", "/api/playtime", map[string]any{"seconds": 5}},
		{"PUT", "/api/players/2", map[string]any{"daily_goal": 1, "play_minutes": nil, "stars": 1}},
	} {
		t.Run(c.method+" "+c.path, func(t *testing.T) {
			w := apitest.New(t)
			browser := w.Browser()
			browser.SetCookie("hub_session", "tok-Papa")
			answer := browser.Do(c.method, c.path, c.body)
			if answer.Status != 403 || answer.Code() != "csrf" {
				t.Errorf("%d %s", answer.Status, answer.Body)
			}
		})
	}
}

func TestAnEndedParentLoginDoesNotHideTheChildren(t *testing.T) {
	w := apitest.New(t)
	papa := w.As("Papa")
	if got := len(papa.Get("/api/players").List()); got != 3 {
		t.Errorf("%d people", got)
	}
	// Ask the hub again rather than the copy of a moment ago
	w.Auth.Forget()
	w.Client.Transport = func(path string, headers map[string]string) (int, []byte, error) {
		if strings.Contains(path, "/people") {
			return 403, nil, nil
		}
		return w.Hub.Transport(path, headers)
	}
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set("Authorization", "Bearer tok-Papa")
	if err := w.Auth.RefreshPeople(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	var active int
	if err := w.DB.QueryRow("SELECT COUNT(*) FROM people WHERE active = 1").Scan(&active); err != nil || active != 3 {
		t.Errorf("active people: %d (%v)", active, err)
	}
}

func TestSomeoneWithoutAColorHasNull(t *testing.T) {
	w := apitest.New(t)
	w.As("Ben").Get("/api/me").EqualJSON(`{
		"mode": "hub", "person": {"id": 3, "name": "Ben", "role": "CHILD", "color": null}, "people": [],
		"login_url": "https://home.local.example/?next=", "logout_url": "https://home.local.example/logout?next="}`)
}

func TestTheHubNeedsNoLoginUrlWhenItsPublicAddressIsMissing(t *testing.T) {
	// HUB_PUBLIC_URL unset: the hub's own address, without a slash at its end
	w := apitest.New(t)
	t.Setenv("HUB_PUBLIC_URL", "")
	t.Setenv("HUB_URL", "http://hub.test:8086/")
	apitest.EqualJSON(t, w.Browser().Get("/api/me").Body,
		`{"detail": {"code": "not_logged_in", "login_url": "http://hub.test:8086/?next="}}`)
}

// A fault of the app is answered as Starlette does: the plain text "Internal Server Error", nothing of what went wrong.
func TestAnUnexpectedErrorIsPlainText(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	assertStatus(t, mia.Get("/api/state"), 200)
	// A broken database
	if _, err := w.DB.Exec("DROP TABLE people"); err != nil {
		t.Fatal(err)
	}
	answer := mia.Get("/api/state", apitest.Headers{"Accept": "application/json"})
	assertStatus(t, answer, 500)
	if string(answer.Body) != "Internal Server Error" {
		t.Errorf("body %q", answer.Body)
	}
	if got := answer.Header.Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Errorf("content type %q", got)
	}
}
