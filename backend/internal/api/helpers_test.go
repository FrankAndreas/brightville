package api_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
	"github.com/frankandreas/brightville/backend-go/internal/game"
)

// The helpers the Python tests define in each file (visit, play, buy, learn, ...), in one place: the arguments are all
// given, where Python had defaults.

func visit(b *apitest.Browser, building string, stars int, key string) *apitest.Response {
	return b.Post("/api/visits", map[string]any{"building": building, "stars": stars, "key": key})
}

func play(b *apitest.Browser, building, key string) *apitest.Response {
	return b.Post("/api/plays", map[string]any{"building": building, "key": key})
}

func freeVisit(b *apitest.Browser, building, key string) *apitest.Response {
	return b.Post("/api/free-visits", map[string]any{"building": building, "key": key})
}

// learn is today's two learning visits: the shop's door opens.
func learn(b *apitest.Browser, day string) {
	visit(b, "school", 10, day+"-1")
	visit(b, "school", 10, day+"-2")
}

// setMoney puts Stars and savings in the player's row (the row must exist: after a visit).
func setMoney(t *testing.T, w *apitest.World, stars, savings, personID int) {
	t.Helper()
	if _, err := w.DB.Exec("UPDATE players SET stars = ?, savings = ? WHERE person_id = ?", stars, savings, personID); err != nil {
		t.Fatal(err)
	}
}

func stars(b *apitest.Browser) int { return b.Get("/api/state").Int("stars") }

func assertStatus(t *testing.T, answer *apitest.Response, status int) {
	t.Helper()
	if answer.Status != status {
		t.Fatalf("status %d, want %d: %s", answer.Status, status, answer.Body)
	}
}

// assertRefused: the answer has this status and detail.code.
func assertRefused(t *testing.T, answer *apitest.Response, status int, code string) {
	t.Helper()
	if answer.Status != status || answer.Code() != code {
		t.Fatalf("answer %d %q, want %d %q: %s", answer.Status, answer.Code(), status, code, answer.Body)
	}
}

func day(n int) string { return fmt.Sprintf("2026-11-%02d", n) }

func itoa(n int) string { return fmt.Sprint(n) }

// asRefused is errors.As for a refusal of the game.
func asRefused(err error, target **game.Refused) bool { return errors.As(err, target) }

// rawRequest is a request with this JSON text as its body, as the browser sends it (for what a map can't say, the order of
// its keys).
func rawRequest(t *testing.T, method, path, body string, b *apitest.Browser) *http.Request {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "testserver"
	req.Header.Set("Content-Type", "application/json")
	for name, value := range b.Headers {
		req.Header.Set(name, value)
	}
	return req
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
