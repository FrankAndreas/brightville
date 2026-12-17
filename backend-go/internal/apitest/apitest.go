// Package apitest is the shared setup of the API tests (tests/conftest.py): a database of its own, a hub address, a
// fixed clock and a fake family hub with a parent and two children, per test; browsers that talk straight to the handler.
package apitest

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/frankandreas/family-hub/go/hub"
	"github.com/frankandreas/family-hub/go/hub/fakehub"

	"github.com/frankandreas/brightville/backend-go/internal/api"
	"github.com/frankandreas/brightville/backend-go/internal/apierr"
	"github.com/frankandreas/brightville/backend-go/internal/auth"
	"github.com/frankandreas/brightville/backend-go/internal/clock"
	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/db/q"
	"github.com/frankandreas/brightville/backend-go/internal/people"
)

// The test routes: only the test handler has them (see testRoutes). They stand where the routes of later areas
// will: one behind the login, one for changes, one for parents.
const (
	// LoginRoute answers GET with the person who is logged in.
	LoginRoute = "/api/_test/login"
	// ChangeRoute takes POST, PUT and DELETE behind the login and answers {"changed": true}.
	ChangeRoute = "/api/_test/change"
	// PeopleRoute is for parents: GET and PUT bring the people up to date (auth.RefreshPeople) and answer the names of
	// everyone who may play, children first.
	PeopleRoute = "/api/_test/people"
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
	Handler http.Handler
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

	handler, err := api.New(api.Deps{DB: conn, Auth: a})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/api/_test/", testRoutes(a))
	mux.Handle("/", handler)
	w.Handler = mux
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
	t.Cleanup(clock.Set(func() time.Time { return moment }))
}

func testRoutes(a *auth.Auth) http.Handler {
	mux := http.NewServeMux()
	config := huma.DefaultConfig("test", "0")
	config.CreateHooks = nil
	h := humago.New(mux, config)
	person := huma.Middlewares{a.Middleware(h, false)}
	parent := huma.Middlewares{a.Middleware(h, true)}
	type login struct{ Body people.Person }
	huma.Register(h, huma.Operation{
		OperationID: "test-login", Method: http.MethodGet, Path: LoginRoute, Middlewares: person,
	}, func(ctx context.Context, _ *struct{}) (*login, error) {
		return &login{auth.PersonFrom(ctx)}, nil
	})
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		huma.Register(h, huma.Operation{
			OperationID: "test-change-" + strings.ToLower(method), Method: method, Path: ChangeRoute, Middlewares: person,
		}, func(ctx context.Context, _ *struct{}) (*struct{ Body map[string]bool }, error) {
			return &struct{ Body map[string]bool }{map[string]bool{"changed": true}}, nil
		})
	}
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		huma.Register(h, huma.Operation{
			OperationID: "test-people-" + strings.ToLower(method), Method: method, Path: PeopleRoute, Middlewares: parent,
		}, func(ctx context.Context, _ *struct{}) (*struct{ Body []string }, error) {
			if err := a.RefreshPeople(ctx, requestOf(ctx)); err != nil {
				return nil, err
			}
			rows, err := q.New(a.DB).ActivePeople(ctx)
			if err != nil {
				return nil, apierr.Failed(ctx, "the people", err)
			}
			names := []string{}
			for _, row := range rows {
				names = append(names, row.Name)
			}
			return &struct{ Body []string }{names}, nil
		})
	}
	return mux
}

func requestOf(ctx context.Context) *http.Request { return auth.RequestFrom(ctx) }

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
	handler, err := api.New(api.Deps{DB: w.DB, Auth: w.Auth})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/api/_test/", testRoutes(w.Auth))
	mux.Handle("/", handler)
	w.Handler = mux
}
