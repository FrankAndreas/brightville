package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/frankandreas/brightville/backend-go/internal/apierr"
	"github.com/frankandreas/brightville/backend-go/internal/auth"
	"github.com/frankandreas/brightville/backend-go/internal/films"
	"github.com/frankandreas/brightville/backend-go/internal/gallery"
	"github.com/frankandreas/brightville/backend-go/internal/game"
	"github.com/frankandreas/brightville/backend-go/internal/memtrim"
	"github.com/frankandreas/brightville/backend-go/internal/stickers"
)

// A painting's JSON is at most 9 MiB of image and 500 KiB of thumbnail in characters (Python's max_length); the body has
// room for those, and for the JSON around and escapes in them. Python reads a body of any size, and refuses with a 422 what
// it holds too much of; here a body above this is a 413 of Huma's.
const (
	maxPaintingBody = 12 << 20
	// Python has no time limit for a body: a child's iPad on a poor connection needs its time (the next upload is waiting)
	paintingBodyTime = 2 * time.Minute
)

type PaintingPath struct {
	ID string `path:"painting_id" pattern:"^[A-Za-z0-9_-]{1,64}$"`
}

type keepInput struct {
	PaintingPath
	Body struct {
		// Data URLs; the sizes are checked after decoding
		Image string `json:"image" maxLength:"9437184"`
		Thumb string `json:"thumb" maxLength:"512000"`
	}
}

type partInput struct {
	PaintingPath
	Which string `path:"which"`
}

type okOutput struct{ Body map[string]bool }

type paintingOutput struct{ Body stickers.Painting }

// leftOutText is a text that may be left out, but not be null (Pydantic's str with a default): Huma takes a null for an optional
// property as left out, so the body is told, and refuses it (Resolve). Set tells that it came.
type leftOutText struct {
	Value string
	Set   bool
	null  bool
}

func (t *leftOutText) UnmarshalJSON(raw []byte) error {
	t.Set = true
	if string(raw) == "null" {
		t.null = true
		return nil
	}
	return json.Unmarshal(raw, &t.Value)
}

func (t *leftOutText) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	if t.null {
		return []error{&huma.ErrorDetail{Message: "Input should be a valid string", Location: prefix.String()}}
	}
	return nil
}

// filmTitle is a film's name: at most 60 characters.
type filmTitle struct{ leftOutText }

func (filmTitle) Schema(huma.Registry) *huma.Schema {
	most := 60
	return &huma.Schema{Type: huma.TypeString, MaxLength: &most}
}

// filmLevel is the list a film is for.
type filmLevel struct{ leftOutText }

func (filmLevel) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{Type: huma.TypeString, Enum: []any{"kindergarten", "oberstufe"}}
}

type addFilmInput struct {
	Body struct {
		URL   string    `json:"url" maxLength:"500"`
		Title filmTitle `json:"title,omitempty" required:"false"`
		// Left out: her list (Kindergarten)
		Level filmLevel `json:"level,omitempty" required:"false"`
	}
}

type FilmPath struct {
	ID int64 `path:"film_id"`
}

// registerGallery adds the paintings of Malen, and the Cinema's films.
func (s *server) registerGallery() {
	register(s, s.behind(huma.Operation{
		OperationID: "paintings", Method: http.MethodGet, Path: "/api/paintings",
	}, false), func(ctx context.Context, _ *struct{}) (*struct{ Body []stickers.Painting }, error) {
		list, err := s.gallery.Listing(ctx, int64(auth.PersonFrom(ctx).ID))
		if err != nil {
			return nil, apierr.Failed(ctx, "the paintings", err)
		}
		return &struct{ Body []stickers.Painting }{list}, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "keep-painting", Method: http.MethodPut, Path: "/api/paintings/{painting_id}",
		MaxBodyBytes: maxPaintingBody, BodyReadTimeout: paintingBodyTime,
	}, false), func(ctx context.Context, in *keepInput) (*paintingOutput, error) {
		// The text and pictures of this request are garbage soon after; give the memory back once it is out
		defer memtrim.Soon()
		kept, err := s.gallery.Keep(ctx, int64(auth.PersonFrom(ctx).ID), in.ID, in.Body.Image, in.Body.Thumb)
		var refused *gallery.Refused
		switch {
		case errors.As(err, &refused):
			status := http.StatusUnprocessableEntity
			if refused.Code == "too_large" {
				status = http.StatusRequestEntityTooLarge
			}
			return nil, apierr.New(status, refused.Code, nil)
		case err != nil:
			return nil, apierr.Failed(ctx, "the painting", err)
		}
		return &paintingOutput{kept}, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "painting-part", Method: http.MethodGet, Path: "/api/paintings/{painting_id}/{which}",
	}, false), func(ctx context.Context, in *partInput) (*huma.StreamResponse, error) {
		data, kind, found, err := s.gallery.Part(ctx, int64(auth.PersonFrom(ctx).ID), in.ID, in.Which)
		if err != nil {
			return nil, apierr.Failed(ctx, "the painting", err)
		}
		if !found {
			return nil, apierr.New(http.StatusNotFound, "unknown_painting", nil)
		}
		return &huma.StreamResponse{Body: func(out huma.Context) {
			out.SetHeader("Content-Type", kind)
			out.SetHeader("Content-Length", strconv.Itoa(len(data)))
			// Private to whoever is logged in; checked again every time, so painting further shows at once
			out.SetHeader("Cache-Control", "private, no-cache")
			_, _ = out.BodyWriter().Write(data)
		}}, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "remove-painting", Method: http.MethodDelete, Path: "/api/paintings/{painting_id}",
	}, false), func(ctx context.Context, in *PaintingPath) (*okOutput, error) {
		removed, err := s.gallery.Remove(ctx, int64(auth.PersonFrom(ctx).ID), in.ID)
		if err != nil {
			return nil, apierr.Failed(ctx, "the painting", err)
		}
		if !removed {
			return nil, apierr.New(http.StatusNotFound, "unknown_painting", nil)
		}
		return &okOutput{map[string]bool{"ok": true}}, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "films", Method: http.MethodGet, Path: "/api/films",
	}, false), func(ctx context.Context, _ *struct{}) (*struct{ Body []films.Film }, error) {
		list, err := s.films.Listing(ctx)
		if err != nil {
			return nil, apierr.Failed(ctx, "the films", err)
		}
		return &struct{ Body []films.Film }{list}, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "add-film", Method: http.MethodPost, Path: "/api/films",
	}, true), func(ctx context.Context, in *addFilmInput) (*struct{ Body films.Film }, error) {
		level := in.Body.Level.Value
		if !in.Body.Level.Set {
			level = game.Kindergarten
		}
		film, err := s.films.Add(ctx, in.Body.URL, in.Body.Title.Value, level)
		var refused *films.Refused
		switch {
		case errors.As(err, &refused):
			status := http.StatusConflict
			if refused.Code == "not_youtube" {
				status = http.StatusUnprocessableEntity
			}
			return nil, apierr.New(status, refused.Code, nil)
		case err != nil:
			return nil, apierr.Failed(ctx, "the film", err)
		}
		return &struct{ Body films.Film }{film}, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "remove-film", Method: http.MethodDelete, Path: "/api/films/{film_id}",
	}, true), func(ctx context.Context, in *FilmPath) (*okOutput, error) {
		removed, err := s.films.Remove(ctx, in.ID)
		if err != nil {
			return nil, apierr.Failed(ctx, "the film", err)
		}
		if !removed {
			return nil, apierr.New(http.StatusNotFound, "unknown_film", nil)
		}
		return &okOutput{map[string]bool{"ok": true}}, nil
	})
}
