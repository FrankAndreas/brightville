// Package apitest is the shared setup of the API tests (tests/conftest.py): a database of its own, a hub address, a
// fixed clock and a fake family hub with a parent and two children, per test; browsers that talk straight to the handler.
package apitest

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/frankandreas/family-hub/go/hub"
	"github.com/frankandreas/family-hub/go/hub/fakehub"

	"github.com/frankandreas/brightville/backend-go/internal/api"
	"github.com/frankandreas/brightville/backend-go/internal/auth"
	"github.com/frankandreas/brightville/backend-go/internal/clock"
	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/game"
	"github.com/frankandreas/brightville/backend-go/internal/shared"
)

// Headers are request headers.
type Headers map[string]string

// CSRF is what a change must carry, as the game's own page sends it.
var CSRF = Headers{auth.CSRFHeader: auth.CSRFValue}

// World is one test's app.
type World struct {
	t       *testing.T
	DB      *sql.DB
	Client  *hub.Client
	Hub     *fakehub.Hub
	Auth    *auth.Auth
	Shared  *shared.Data
	Handler http.Handler
}

// Shared is the data of the repository's shared/ folder, found from the test's working directory.
func Shared(t *testing.T) *shared.Data {
	t.Helper()
	dir, err := shared.Find(".")
	if err != nil {
		t.Fatal(err)
	}
	data, err := shared.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// unset removes an environment variable for the test.
func unset(t *testing.T, name string) {
	t.Helper()
	t.Setenv(name, "")
	os.Unsetenv(name)
}

// New is the setup every test starts with (the `fresh` and `family_hub` fixtures): every test gets a database of its
// own, a hub address and a fixed clock, and a fake hub with Papa (PARENT, id 1), Mia (CHILD, id 2) and Ben (CHILD, id 3).
func New(t *testing.T) *World {
	t.Helper()
	t.Setenv("DATA_DIR", t.TempDir())
	unset(t, "DATABASE_URL")
	t.Setenv("HUB_URL", "http://hub.test")
	t.Setenv("HUB_PUBLIC_URL", "https://home.local.example")
	unset(t, "LOCAL_PEOPLE")
	unset(t, "LOCAL_MODE")
	unset(t, "TZ")
	unset(t, "ALLOWED_HOSTS")
	SetTime(t, "2026-11-12 10:00")

	path, err := db.Path()
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Setup(conn); err != nil {
		t.Fatal(err)
	}
	client := &hub.Client{DefaultAppKey: "brightville"}
	a := auth.New(conn, client)
	a.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	w := &World{t: t, DB: conn, Client: client, Auth: a}
	w.Hub = fakehub.New(client, a.Forget)
	w.Hub.Add("Papa", "PARENT", fakehub.Color("#3366cc"))
	w.Hub.Add("Mia", "CHILD", fakehub.Color("#ff66aa"))
	w.Hub.Add("Ben", "CHILD")

	w.Shared = Shared(t)
	handler, err := api.New(api.Deps{DB: conn, Auth: a, Shared: w.Shared})
	if err != nil {
		t.Fatal(err)
	}
	w.Handler = handler
	// The clock stands still in tests: the cool-down between visits is tested on its own
	t.Cleanup(game.SetCooldown(false))
	t.Cleanup(func() {
		client.Forget(nil)
		a.Forget()
		conn.Close()
	})
	return w
}

// SetTime stops the clock at the moment ("2026-11-12 10:00", Zurich time) for the rest of the test.
func SetTime(t *testing.T, text string) {
	t.Helper()
	zone, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		t.Fatal(err)
	}
	moment, err := time.ParseInLocation("2006-01-02 15:04", text, zone)
	if err != nil {
		t.Fatal(err)
	}
	SetMoment(t, moment)
}

// SetMoment stops the clock at the moment for the rest of the test.
func SetMoment(t *testing.T, moment time.Time) {
	t.Helper()
	t.Cleanup(clock.Set(func() time.Time { return moment }))
}

// Response is an answer of the handler.
type Response struct {
	t      *testing.T
	Status int
	Header http.Header
	Body   []byte
}

// JSON is the body as a JSON object.
func (r *Response) JSON() map[string]any {
	r.t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.Body, &m); err != nil {
		r.t.Fatalf("answer %d is not a JSON object (%v): %s", r.Status, err, r.Body)
	}
	return m
}

// At is the value in the body at path: a key of an object (string) or a place in a list (int); nil when it isn't there.
func (r *Response) At(path ...any) any {
	r.t.Helper()
	var value any
	if err := json.Unmarshal(r.Body, &value); err != nil {
		r.t.Fatalf("answer %d is not JSON (%v): %s", r.Status, err, r.Body)
	}
	for _, step := range path {
		switch step := step.(type) {
		case string:
			object, _ := value.(map[string]any)
			value = object[step]
		case int:
			list, _ := value.([]any)
			if step < 0 || step >= len(list) {
				return nil
			}
			value = list[step]
		}
	}
	return value
}

// Int is the whole number in the body at path (see At); it fails the test when it isn't one.
func (r *Response) Int(path ...any) int {
	r.t.Helper()
	number, ok := r.At(path...).(float64)
	if !ok || number != float64(int(number)) {
		r.t.Fatalf("no whole number at %v: %s", path, r.Body)
	}
	return int(number)
}

// List is the body as a JSON list.
func (r *Response) List() []any {
	r.t.Helper()
	var l []any
	if err := json.Unmarshal(r.Body, &l); err != nil {
		r.t.Fatalf("answer %d is not a JSON list (%v): %s", r.Status, err, r.Body)
	}
	return l
}

// Names are the "name" of each member of a list body (the tests' names(answer)).
func (r *Response) Names() []string {
	r.t.Helper()
	names := []string{}
	for _, item := range r.List() {
		name, _ := item.(map[string]any)["name"].(string)
		names = append(names, name)
	}
	return names
}

// Detail is the body's "detail".
func (r *Response) Detail() any { return r.JSON()["detail"] }

// Code is the body's detail.code ("" when there is none).
func (r *Response) Code() string {
	r.t.Helper()
	if detail, ok := r.Detail().(map[string]any); ok {
		code, _ := detail["code"].(string)
		return code
	}
	return ""
}

// EqualJSON fails the test unless the body is the JSON text `want`, value for value.
func (r *Response) EqualJSON(want string) {
	r.t.Helper()
	EqualJSON(r.t, r.Body, want)
}

// EqualJSON fails the test unless got is the JSON text `want`, value for value.
func EqualJSON(t *testing.T, got []byte, want string) {
	t.Helper()
	var a, b any
	if err := json.Unmarshal(got, &a); err != nil {
		t.Fatalf("not JSON (%v): %s", err, got)
	}
	if err := json.Unmarshal([]byte(want), &b); err != nil {
		t.Fatalf("bad test: %v", err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Browser is what Starlette's TestClient is: it keeps cookies the server sets, and sends its own headers.
type Browser struct {
	w       *World
	Headers Headers
	cookies map[string]string
}

// Browser is a browser that is not logged in.
func (w *World) Browser() *Browser {
	return &Browser{w: w, Headers: Headers{}, cookies: map[string]string{}}
}

// As is a browser logged in at the hub as this person (as_person): their hub_session cookie, and the header a change
// needs.
func (w *World) As(name string) *Browser {
	b := w.Browser()
	b.SetCookie("hub_session", fakehub.Token(name))
	b.Headers[auth.CSRFHeader] = auth.CSRFValue
	return b
}

// SetCookie puts a cookie in the browser's jar.
func (b *Browser) SetCookie(name, value string) { b.cookies[name] = value }

// Cookie is a cookie of the jar ("" when there is none).
func (b *Browser) Cookie(name string) string { return b.cookies[name] }

// Do sends a request; body (unless nil) goes as JSON. The browser's headers go along, then the extra ones.
func (b *Browser) Do(method, path string, body any, extra ...Headers) *Response {
	b.w.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			b.w.t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Host = "testserver"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for name, value := range b.Headers {
		req.Header.Set(name, value)
	}
	for _, h := range extra {
		for name, value := range h {
			req.Header.Set(name, value)
		}
	}
	for name, value := range b.cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	return b.send(req)
}

// Send sends a request as it is, with the cookies of the jar.
func (b *Browser) Send(req *http.Request) *Response {
	for name, value := range b.cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	return b.send(req)
}

func (b *Browser) send(req *http.Request) *Response {
	rec := httptest.NewRecorder()
	b.w.Handler.ServeHTTP(rec, req)
	result := rec.Result()
	for _, cookie := range result.Cookies() {
		if cookie.MaxAge < 0 {
			delete(b.cookies, cookie.Name)
		} else {
			b.cookies[cookie.Name] = cookie.Value
		}
	}
	return &Response{t: b.w.t, Status: rec.Code, Header: rec.Header(), Body: rec.Body.Bytes()}
}

func (b *Browser) Get(path string, extra ...Headers) *Response {
	b.w.t.Helper()
	return b.Do(http.MethodGet, path, nil, extra...)
}

func (b *Browser) Post(path string, body any, extra ...Headers) *Response {
	b.w.t.Helper()
	return b.Do(http.MethodPost, path, body, extra...)
}

func (b *Browser) Put(path string, body any, extra ...Headers) *Response {
	b.w.t.Helper()
	return b.Do(http.MethodPut, path, body, extra...)
}

// Rebuild makes the app's handler again, as a start does: for settings read only then (ALLOWED_HOSTS).
func (w *World) Rebuild(t *testing.T) {
	t.Helper()
	handler, err := api.New(api.Deps{DB: w.DB, Auth: w.Auth, Shared: w.Shared})
	if err != nil {
		t.Fatal(err)
	}
	w.Handler = handler
}

func (b *Browser) Delete(path string, extra ...Headers) *Response {
	b.w.t.Helper()
	return b.Do(http.MethodDelete, path, nil, extra...)
}
