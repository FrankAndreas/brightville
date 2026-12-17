// Package api builds the HTTP handler: Brightville's routes, served with Huma on net/http, and the edge in front of
// them (edge.go).
package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/frankandreas/brightville/backend-go/internal/apierr"
	"github.com/frankandreas/brightville/backend-go/internal/auth"
	"github.com/frankandreas/brightville/backend-go/internal/config"
	"github.com/frankandreas/brightville/backend-go/internal/dates"
	"github.com/frankandreas/brightville/backend-go/internal/films"
	"github.com/frankandreas/brightville/backend-go/internal/gallery"
	"github.com/frankandreas/brightville/backend-go/internal/grammar"
	"github.com/frankandreas/brightville/backend-go/internal/listen"
	"github.com/frankandreas/brightville/backend-go/internal/reading"
	"github.com/frankandreas/brightville/backend-go/internal/room"
	"github.com/frankandreas/brightville/backend-go/internal/school"
	"github.com/frankandreas/brightville/backend-go/internal/shared"
	"github.com/frankandreas/brightville/backend-go/internal/speak"
	"github.com/frankandreas/brightville/backend-go/internal/stickers"
	"github.com/frankandreas/brightville/backend-go/internal/vocab"
	"github.com/frankandreas/brightville/backend-go/internal/wardrobe"
	"github.com/frankandreas/brightville/backend-go/internal/writing"
)

// Deps is what the handlers need. Its fields come with the parts that use them.
type Deps struct {
	DB *sql.DB
	// Auth says who is playing (nil: a new one for DB, asked of the hub as the HUB_* settings say).
	Auth *auth.Auth
	// Shared is the data of the shared/ folder (shared.Load), read once at the start.
	Shared *shared.Data
}

type server struct {
	Deps
	api      huma.API
	wardrobe *wardrobe.Wardrobe
	room     *room.Room
	stickers *stickers.Stickers
	gallery  *gallery.Gallery
	films    *films.Films
	writing  *writing.Writing
	school   *school.School
	vocab    *vocab.Vocab
	listen   *listen.Listen
	speak    *speak.Speak
	grammar  *grammar.Grammar
	reading  *reading.Reading
	dates    *dates.Dates
}

// New returns the API handler, with everything main.py puts around the routes. It fails when ALLOWED_HOSTS has a name
// Starlette's TrustedHostMiddleware refuses (a wildcard anywhere but at the start, as "*.example.com").
func New(deps Deps) (http.Handler, error) {
	if deps.Shared == nil {
		return nil, errors.New("api: the data of the shared folder is missing")
	}
	if deps.Auth == nil {
		deps.Auth = auth.New(deps.DB, newClient())
	}
	mux := http.NewServeMux()
	s := &server{Deps: deps, api: humago.New(mux, newConfig())}
	s.wardrobe = &wardrobe.Wardrobe{DB: deps.DB, Data: deps.Shared}
	s.room = &room.Room{DB: deps.DB, Data: deps.Shared}
	s.stickers = &stickers.Stickers{DB: deps.DB, Data: deps.Shared, Wardrobe: s.wardrobe}
	s.gallery = &gallery.Gallery{DB: deps.DB}
	s.films = &films.Films{DB: deps.DB}
	s.writing = &writing.Writing{DB: deps.DB}
	s.school = &school.School{DB: deps.DB, Ladders: deps.Shared.Ladders}
	s.vocab = &vocab.Vocab{DB: deps.DB, Boxes: deps.Shared.Boxes}
	s.listen = &listen.Listen{DB: deps.DB}
	s.speak = &speak.Speak{DB: deps.DB}
	s.grammar = &grammar.Grammar{DB: deps.DB}
	s.reading = &reading.Reading{DB: deps.DB}
	s.dates = &dates.Dates{DB: deps.DB}
	s.api.UseMiddleware(keepRequest, s.onlyKnownKeys)
	s.registerHealth()
	s.registerLogin()
	s.registerGame()
	s.registerPlayers()
	s.registerShops()
	s.registerGallery()
	s.registerLessons()
	return edge(unrouted(mux), config.AllowedHosts())
}

func init() {
	// A key that differs from a property's name only in case is another key, as it is for Pydantic: Huma would take it for the
	// property (and refuse nothing in a body that takes no other keys)
	huma.ValidateStrictCasing = true
}

func newConfig() huma.Config {
	cfg := huma.DefaultConfig("Brightville", "0.1.0")
	// The Python app has no API document either, and no docs page
	cfg.OpenAPIPath, cfg.DocsPath, cfg.SchemasPath = "", "", ""
	// No "$schema" property in response bodies: the answers are plain JSON
	cfg.CreateHooks = nil
	// A fault answers as Starlette does: the text "Internal Server Error"
	cfg.Formats[apierr.PlainFormatName] = apierr.PlainFormat
	return cfg
}

// behind adds the login to an operation: the person must be logged in (and, with parentOnly, a parent: 403
// parents_only). The handler reads them with auth.PersonFrom.
func (s *server) behind(op huma.Operation, parentOnly bool) huma.Operation {
	op.Middlewares = append(op.Middlewares, s.Auth.Middleware(s.api, parentOnly))
	return op
}

// register adds a route. A change that has begun is finished, also when the client hangs up: its handler's context
// doesn't end with the request.
func register[I, O any](s *server, op huma.Operation, handler func(context.Context, *I) (*O, error)) {
	if op.Method != http.MethodGet {
		change := handler
		handler = func(ctx context.Context, in *I) (*O, error) { return change(context.WithoutCancel(ctx), in) }
	}
	huma.Register(s.api, op, handler)
}

type healthOutput struct {
	Body map[string]string
}

// registerHealth adds /health: no login, for Docker's health check and the update script.
func (s *server) registerHealth() {
	register(s, huma.Operation{
		OperationID: "health", Method: http.MethodGet, Path: "/health",
	}, func(ctx context.Context, _ *struct{}) (*healthOutput, error) {
		return &healthOutput{map[string]string{"status": "ok"}}, nil
	})
}
