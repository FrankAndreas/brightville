// Package auth says who is playing (auth.py). With the family hub: the hub's login, as in the sibling apps (the cookie
// `hub_session`, set for local.<domain>, or the same token as a Bearer). Without: the person picked on the page (package
// local), kept in a cookie.
//
// Requests from outside never get this far: the edge of the API (package api) refuses everything that carries
// Cf-Connecting-Ip.
package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/frankandreas/family-hub/go/hub"

	"github.com/frankandreas/brightville/backend-go/internal/apierr"
	"github.com/frankandreas/brightville/backend-go/internal/config"
	"github.com/frankandreas/brightville/backend-go/internal/local"
	"github.com/frankandreas/brightville/backend-go/internal/people"
	"github.com/frankandreas/brightville/backend-go/internal/pytext"
)

const (
	HubCookie   = "hub_session"
	LocalCookie = "bv_person"
	// CSRFHeader: a change must carry this header. Another site can make the browser send the cookie (sibling apps share
	// the site), but not a custom header without this app allowing it.
	CSRFHeader = "X-Requested-With"
	CSRFValue  = "brightville"
	// RenewHeader: the hub login is in its last week; the page sends the browser once through the hub, which renews it.
	RenewHeader = "X-Hub-Renew"
	// PeopleSeconds is how long the copy of the hub's people counts as fresh (as the hub client keeps a session).
	PeopleSeconds = hub.CacheSeconds
)

var safeMethods = map[string]bool{http.MethodGet: true, http.MethodHead: true, http.MethodOptions: true}

// Auth resolves the requests' logins. It owns the memory of when the people were last asked of the hub, so each test
// starts afresh.
type Auth struct {
	DB  *sql.DB
	Hub *hub.Client
	Log *slog.Logger
	// Now is the clock of the people's freshness (nil: time.Now); tests move it.
	Now func() time.Time

	mu       sync.Mutex
	peopleAt time.Time // when the people were last taken from the hub; zero: not yet
}

// New is the login of the app's database, asked through client.
func New(conn *sql.DB, client *hub.Client) *Auth { return &Auth{DB: conn, Hub: client} }

func (a *Auth) log() *slog.Logger {
	if a.Log != nil {
		return a.Log
	}
	return slog.Default()
}

func (a *Auth) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// Forget makes the next RefreshPeople ask the hub again (forget_people: tests, after a change in the fake hub).
func (a *Auth) Forget() {
	a.mu.Lock()
	a.peopleAt = time.Time{}
	a.mu.Unlock()
}

// cookie is the value of a request cookie; of two with one name the last counts, as Starlette's cookie parser has it.
func cookie(r *http.Request, name string) string {
	value := ""
	for _, c := range r.Cookies() {
		if c.Name == name {
			value = c.Value
		}
	}
	return value
}

// HubLogin is the request's hub login (nil: none): a Bearer token, else the cookie.
func HubLogin(r *http.Request) *hub.Login {
	scheme, value, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if strings.ToLower(scheme) == "bearer" && pytext.Strip(value) != "" {
		return &hub.Login{Token: pytext.Strip(value)}
	}
	if token := cookie(r, HubCookie); token != "" {
		return &hub.Login{Token: token}
	}
	return nil
}

// LoginURL is where the page sends the browser to log in (it adds its own address after `next=`); null without a hub.
func (a *Auth) LoginURL() *string {
	if !config.HubEnabled() {
		return nil
	}
	url := a.Hub.PublicURL() + "/?next="
	return &url
}

// LogoutURL is where the page sends the browser to log out; null without a hub.
func (a *Auth) LogoutURL() *string {
	if !config.HubEnabled() {
		return nil
	}
	url := a.Hub.PublicURL() + "/logout?next="
	return &url
}

// LocalPerson is the person picked on the page in local mode (nil: nobody, or someone no longer named).
func LocalPerson(r *http.Request) *people.Person {
	chosen := cookie(r, LocalCookie)
	for _, p := range local.People() {
		if strconv.Itoa(p.ID) == chosen {
			person := people.FromLocal(p)
			return &person
		}
	}
	return nil
}

// CheckConfigured: without HUB_URL only an explicit LOCAL_MODE=1 lets anyone in. A forgotten setting must not open the
// parents' page.
func CheckConfigured() error {
	if !config.HubEnabled() && !local.Enabled() {
		return apierr.New(http.StatusServiceUnavailable, "not_configured", nil)
	}
	return nil
}

// CheckCSRF: a change must carry the header only this app's page sends.
func CheckCSRF(r *http.Request) error {
	if !safeMethods[r.Method] && r.Header.Get(CSRFHeader) != CSRFValue {
		return apierr.New(http.StatusForbidden, "csrf", nil)
	}
	return nil
}

// Resolve is the person behind the request (current_person), and whether the hub login asks to be renewed. The errors
// are the API's answers: 503 not_configured, 403 csrf, 401 not_logged_in (with login_url), 403 no_access, 503
// hub_unavailable; anything else is an error 500.
func (a *Auth) Resolve(r *http.Request) (people.Person, bool, error) {
	if err := CheckConfigured(); err != nil {
		return people.Person{}, false, err
	}
	if err := CheckCSRF(r); err != nil {
		return people.Person{}, false, err
	}
	// Remembering the person is a change that is finished when the client hangs up
	write := context.WithoutCancel(r.Context())
	if !config.HubEnabled() {
		person := LocalPerson(r)
		if person == nil {
			return people.Person{}, false, apierr.New(http.StatusUnauthorized, "not_logged_in", map[string]any{"login_url": nil})
		}
		if err := people.Remember(write, a.DB, *person); err != nil {
			return people.Person{}, false, apierr.Failed(write, "remembering the person", err)
		}
		return *person, false, nil
	}
	login := HubLogin(r)
	if login == nil {
		return people.Person{}, false, a.notLoggedIn()
	}
	session, err := a.Hub.Session(*login)
	if errors.Is(err, hub.ErrUnavailable) {
		a.log().Warn(fmt.Sprintf("The family hub can't be reached (%s)", err))
		return people.Person{}, false, apierr.New(http.StatusServiceUnavailable, "hub_unavailable", nil)
	}
	if err != nil {
		return people.Person{}, false, err
	}
	if session.Person == nil {
		return people.Person{}, false, a.notLoggedIn()
	}
	if !session.Access {
		return people.Person{}, false, apierr.New(http.StatusForbidden, "no_access", nil)
	}
	person := people.FromHub(*session.Person)
	if err := people.Remember(write, a.DB, person); err != nil {
		return people.Person{}, false, apierr.Failed(write, "remembering the person", err)
	}
	return person, session.Renew, nil
}

func (a *Auth) notLoggedIn() error {
	return apierr.New(http.StatusUnauthorized, "not_logged_in", map[string]any{"login_url": a.LoginURL()})
}

// RefreshPeople brings the copy of who may play up to date, for the parent area: from the hub at most once per
// PeopleSeconds, as the parents' page asks with every list, change and unfolded diary. An empty answer is a login that
// just ended, not a family that left: the list stays as it is.
func (a *Auth) RefreshPeople(ctx context.Context, r *http.Request) error {
	ctx = context.WithoutCancel(ctx)
	if !config.HubEnabled() {
		var everyone []people.Person
		for _, p := range local.People() {
			everyone = append(everyone, people.FromLocal(p))
		}
		return people.ReplaceAll(ctx, a.DB, everyone)
	}
	login := HubLogin(r)
	if login == nil {
		return nil
	}
	a.mu.Lock()
	fresh := !a.peopleAt.IsZero() && a.now().Sub(a.peopleAt) < PeopleSeconds*time.Second
	a.mu.Unlock()
	if fresh {
		return nil
	}
	fetched, err := a.Hub.FetchPeople(*login)
	if errors.Is(err, hub.ErrUnavailable) {
		// The parent got in on the hub client's grace: show the copy from the last time the hub answered
		a.log().Warn(fmt.Sprintf(
			"The family hub can't be reached (%s); the parents' page shows the people as last known", err))
		return nil
	}
	if err != nil {
		return err
	}
	if len(fetched) == 0 {
		return nil
	}
	everyone := make([]people.Person, 0, len(fetched))
	for _, p := range fetched {
		everyone = append(everyone, people.FromHub(p))
	}
	if err := people.ReplaceAll(ctx, a.DB, everyone); err != nil {
		return apierr.Failed(ctx, "the people", err)
	}
	a.mu.Lock()
	a.peopleAt = a.now()
	a.mu.Unlock()
	return nil
}

type (
	personKey  struct{}
	requestKey struct{}
)

// PersonFrom is the person Middleware resolved for the request.
func PersonFrom(ctx context.Context) people.Person { return ctx.Value(personKey{}).(people.Person) }

// RequestFrom is the HTTP request of a route behind Middleware.
func RequestFrom(ctx context.Context) *http.Request { return ctx.Value(requestKey{}).(*http.Request) }

// Middleware is the Huma operation middleware of the routes behind the login: it resolves the person (PersonFrom), sets
// X-Hub-Renew when the hub asks, or answers the error. parentOnly adds the `parent` rule: 403 parents_only.
func (a *Auth) Middleware(api huma.API, parentOnly bool) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		r, _ := humago.Unwrap(ctx)
		person, renew, err := a.Resolve(r)
		if err == nil && parentOnly && !person.IsParent() {
			err = apierr.New(http.StatusForbidden, "parents_only", nil)
		}
		if err != nil {
			apierr.Write(api, ctx, err)
			return
		}
		if renew {
			ctx = &renewing{ctx}
		}
		ctx = huma.WithValue(ctx, personKey{}, person)
		next(huma.WithValue(ctx, requestKey{}, r))
	}
}

// renewing adds X-Hub-Renew to an answer that went well: an error answer doesn't ask for the renewal (the next request
// will).
type renewing struct{ inner }

// inner names the embedded context otherwise than Context, which huma.Context has as a method
type inner = huma.Context

func (c *renewing) SetStatus(code int) {
	if code < http.StatusBadRequest {
		c.inner.SetHeader(RenewHeader, "1")
	}
	c.inner.SetStatus(code)
}

// Unwrap lets humago.Unwrap reach the request.
func (c *renewing) Unwrap() huma.Context { return c.inner }
