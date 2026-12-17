package api_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/frankandreas/brightville/backend-go/internal/api"
	"github.com/frankandreas/brightville/backend-go/internal/apitest"
)

// What main.py puts around the routes: the names ALLOWED_HOSTS lets in (Starlette's TrustedHostMiddleware), the
// refusal of everything through the tunnel, and the painting uploads in turn. Python has no tests of these.

func get(w *apitest.World, host string, headers ...apitest.Headers) *apitest.Response {
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Host = host
	for _, h := range headers {
		for k, v := range h {
			req.Header.Set(k, v)
		}
	}
	return w.Browser().Send(req)
}

// handlerWith is the app's handler with ALLOWED_HOSTS set as given.
func handlerWith(t *testing.T, hosts string) *apitest.World {
	t.Helper()
	w := apitest.New(t)
	t.Setenv("ALLOWED_HOSTS", hosts)
	w.Rebuild(t)
	return w
}

func TestAllowedHostsLetOnlyTheirNamesAndTheLocalOnesIn(t *testing.T) {
	w := handlerWith(t, "game.example.com, other.example.com ,")
	for _, host := range []string{
		"game.example.com", "other.example.com", "GAME.example.com", "game.example.com:8443",
		"localhost", "localhost:8000", "127.0.0.1", "127.0.0.1:8000", "backend", "backend:8000",
	} {
		if got := get(w, host).Status; got != 200 {
			t.Errorf("host %s: %d", host, got)
		}
	}
	for _, host := range []string{"evil.test", "game.example.com.evil.test", "", "a b", "game.example.com/x", "[::1]:8000"} {
		answer := get(w, host)
		if answer.Status != 400 || string(answer.Body) != "Invalid host header" ||
			answer.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
			t.Errorf("host %q: %d %q %s", host, answer.Status, answer.Body, answer.Header.Get("Content-Type"))
		}
	}
}

func TestWithoutAllowedHostsAnyNameGetsIn(t *testing.T) {
	w := handlerWith(t, "")
	for _, host := range []string{"evil.test", "anything", ""} {
		if got := get(w, host).Status; got != 200 {
			t.Errorf("host %q: %d", host, got)
		}
	}
}

func TestAllowedHostsWithWildcards(t *testing.T) {
	w := handlerWith(t, "*.example.com")
	for host, want := range map[string]int{
		"a.example.com": 200, "a.b.example.com": 200, "example.com": 400, "evilexample.com": 400,
	} {
		if got := get(w, host).Status; got != want {
			t.Errorf("host %s: %d, want %d", host, got, want)
		}
	}
	w = handlerWith(t, "*")
	if got := get(w, "whatever.test").Status; got != 200 {
		t.Errorf("the name * lets anything in: %d", got)
	}
}

func TestAWwwNameIsSentToTheRightOne(t *testing.T) {
	w := handlerWith(t, "www.example.com")
	answer := get(w, "example.com")
	if answer.Status != http.StatusTemporaryRedirect || answer.Header.Get("Location") != "http://www.example.com/health" {
		t.Errorf("%d %q", answer.Status, answer.Header.Get("Location"))
	}
}

func TestAWildcardInTheMiddleOfANameStopsTheStart(t *testing.T) {
	for _, bad := range []string{"a*b.example.com", "*example.com", "game.*"} {
		t.Setenv("ALLOWED_HOSTS", bad)
		w := apitest.New(t)
		t.Setenv("ALLOWED_HOSTS", bad)
		if _, err := api.New(api.Deps{DB: w.DB, Auth: w.Auth, Shared: w.Shared}); err == nil {
			t.Errorf("ALLOWED_HOSTS=%s was accepted", bad)
		}
	}
}

// Python's order, from the outside in: the painting uploads in turn, the tunnel, the host names
func TestTheTunnelIsRefusedBeforeTheHostIsLookedAt(t *testing.T) {
	w := handlerWith(t, "game.example.com")
	answer := get(w, "evil.test", apitest.Headers{"Cf-Connecting-Ip": "203.0.113.9"})
	if answer.Status != 403 || answer.Code() != "home_only" {
		t.Errorf("%d %s", answer.Status, answer.Body)
	}
}

func TestAnEmptyTunnelHeaderIsStillTheTunnel(t *testing.T) {
	w := apitest.New(t)
	if got := get(w, "testserver", apitest.Headers{"Cf-Connecting-Ip": ""}).Status; got != 403 {
		t.Errorf("status %d", got)
	}
}

func TestWhatNoRouteTakesIsFastAPIsAnswer(t *testing.T) {
	w := apitest.New(t)
	b := w.Browser()
	answer := b.Get("/api/nothing")
	if answer.Status != 404 || string(answer.Body) != `{"detail":"Not Found"}` {
		t.Errorf("%d %s", answer.Status, answer.Body)
	}
	answer = b.Post("/health", nil)
	if answer.Status != 405 || answer.Header.Get("Allow") != "GET" {
		t.Errorf("%d Allow %q %s", answer.Status, answer.Header.Get("Allow"), answer.Body)
	}
	answer.EqualJSON(`{"detail": "Method Not Allowed"}`)
	// FastAPI's routes don't take HEAD
	if got := b.Do(http.MethodHead, "/health", nil).Status; got != 405 {
		t.Errorf("HEAD: %d", got)
	}
	// A slash too many or too few is a redirect, with the query
	for path, to := range map[string]string{
		"/health/": "http://testserver/health", "/api/me/?a=1": "http://testserver/api/me?a=1",
	} {
		answer := b.Get(path)
		if answer.Status != http.StatusTemporaryRedirect || answer.Header.Get("Location") != to {
			t.Errorf("%s: %d %q", path, answer.Status, answer.Header.Get("Location"))
		}
	}
	if got := b.Get("/api/nothing/").Status; got != 404 {
		t.Errorf("/api/nothing/: %d", got)
	}
}

func TestOnlyTwoPaintingsAreReadAtOnceAndTheOthersWait(t *testing.T) {
	var mu sync.Mutex
	running, most := 0, 0
	release := make(chan struct{})
	entered := make(chan struct{}, 8)
	handler := api.UploadGate(api.UploadsAtOnce, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		running++
		most = max(most, running)
		mu.Unlock()
		entered <- struct{}{}
		<-release
		mu.Lock()
		running--
		mu.Unlock()
	}))
	var done sync.WaitGroup
	for range 5 {
		done.Add(1)
		go func() {
			defer done.Done()
			handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPut, "/api/paintings/abc", nil))
		}()
	}
	for range 2 {
		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			t.Fatal("two uploads should have started")
		}
	}
	select {
	case <-entered:
		t.Fatal("a third upload started while two were running")
	case <-time.After(150 * time.Millisecond):
	}
	close(release)
	done.Wait()
	if most != 2 {
		t.Errorf("most uploads at once: %d", most)
	}
}

func TestOtherRequestsAreNotHeldBackByTheUploads(t *testing.T) {
	block := make(chan struct{})
	handler := api.UploadGate(1, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/paintings/") {
			<-block
		}
	}))
	started := make(chan struct{})
	go func() {
		close(started)
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPut, "/api/paintings/a", nil))
	}()
	<-started
	time.Sleep(50 * time.Millisecond)
	finished := make(chan struct{})
	go func() {
		// A GET of the paintings, a PUT somewhere else and a DELETE need no turn
		for _, r := range []*http.Request{
			httptest.NewRequest(http.MethodGet, "/api/paintings/a", nil),
			httptest.NewRequest(http.MethodPut, "/api/room/placed", nil),
			httptest.NewRequest(http.MethodDelete, "/api/paintings/a", nil),
		} {
			handler.ServeHTTP(httptest.NewRecorder(), r)
		}
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Error("another request waited for the upload")
	}
	close(block)
}

func TestAnUploadThatHangsUpWhileWaitingLeavesTheQueue(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	handler := api.UploadGate(1, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-block }))
	go handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPut, "/api/paintings/a", nil))
	time.Sleep(50 * time.Millisecond)
	ctx, cancel := contextWithCancel()
	req := httptest.NewRequest(http.MethodPut, "/api/paintings/b", nil).WithContext(ctx)
	returned := make(chan struct{})
	go func() {
		handler.ServeHTTP(httptest.NewRecorder(), req)
		close(returned)
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Error("a request that hung up kept waiting")
	}
}
