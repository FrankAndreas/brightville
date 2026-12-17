package api

import (
	"context"
	"net/http"
	"strconv"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/frankandreas/family-hub/go/hub"

	"github.com/frankandreas/brightville/backend-go/internal/apierr"
	"github.com/frankandreas/brightville/backend-go/internal/auth"
	"github.com/frankandreas/brightville/backend-go/internal/config"
	"github.com/frankandreas/brightville/backend-go/internal/local"
	"github.com/frankandreas/brightville/backend-go/internal/people"
)

// newClient is the family hub as this app sees it: HUB_URL, HUB_PUBLIC_URL and HUB_APP_KEY (default brightville).
func newClient() *hub.Client { return &hub.Client{DefaultAppKey: "brightville"} }

type meBody struct {
	Mode      string          `json:"mode"`
	Person    *people.Person  `json:"person"`
	People    []people.Person `json:"people"`
	LoginURL  *string         `json:"login_url"`
	LogoutURL *string         `json:"logout_url"`
}

type meOutput struct {
	Renew string `header:"X-Hub-Renew"`
	Body  meBody
}

type chooseInput struct {
	Body struct {
		ID int `json:"id"`
	}
}

type chooseOutput struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
	Body      map[string]bool
}

// registerLogin adds /api/me, who is playing, and /api/local/choose, who is picked without a hub.
func (s *server) registerLogin() {
	register(s, huma.Operation{
		OperationID: "me", Method: http.MethodGet, Path: "/api/me",
	}, func(ctx context.Context, _ *struct{}) (*meOutput, error) {
		// Who is playing. Without a hub nobody may be chosen yet: then `people` lists who can be.
		r := ctx.Value(requestKey{}).(*http.Request)
		if err := auth.CheckConfigured(); err != nil {
			return nil, err
		}
		out := &meOutput{Body: meBody{People: []people.Person{}, LoginURL: s.Auth.LoginURL(), LogoutURL: s.Auth.LogoutURL()}}
		if config.HubEnabled() {
			person, renew, err := s.Auth.Resolve(r)
			if err != nil {
				return nil, err
			}
			out.Body.Mode, out.Body.Person = "hub", &person
			if renew {
				out.Renew = "1"
			}
			return out, nil
		}
		out.Body.Mode = "local"
		out.Body.Person = auth.LocalPerson(r)
		for _, p := range local.People() {
			out.Body.People = append(out.Body.People, people.FromLocal(p))
		}
		return out, nil
	})

	register(s, huma.Operation{
		OperationID: "choose", Method: http.MethodPost, Path: "/api/local/choose",
	}, func(ctx context.Context, in *chooseInput) (*chooseOutput, error) {
		r := ctx.Value(requestKey{}).(*http.Request)
		if config.HubEnabled() {
			return nil, apierr.New(http.StatusNotFound, "not_found", nil)
		}
		if err := auth.CheckConfigured(); err != nil {
			return nil, err
		}
		if err := auth.CheckCSRF(r); err != nil {
			return nil, err
		}
		for _, p := range local.People() {
			if p.ID == in.Body.ID {
				return &chooseOutput{
					SetCookie: http.Cookie{
						Name: auth.LocalCookie, Value: strconv.Itoa(p.ID), Path: "/", MaxAge: 365 * 24 * 3600,
						HttpOnly: true, SameSite: http.SameSiteLaxMode,
					},
					Body: map[string]bool{"ok": true},
				}, nil
			}
		}
		return nil, apierr.New(http.StatusNotFound, "unknown_person", nil)
	})
}

type requestKey struct{}

// keepRequest lets the handlers read their request.
func keepRequest(ctx huma.Context, next func(huma.Context)) {
	r, _ := humago.Unwrap(ctx)
	next(huma.WithValue(ctx, requestKey{}, r))
}
