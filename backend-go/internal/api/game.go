package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/frankandreas/brightville/backend-go/internal/apierr"
	"github.com/frankandreas/brightville/backend-go/internal/auth"
	"github.com/frankandreas/brightville/backend-go/internal/game"
	"github.com/frankandreas/brightville/backend-go/internal/shared"
	"github.com/frankandreas/brightville/backend-go/internal/stickers"
)

// buildingOf is the building a request names, of the kind the route takes: 404 unknown_building, 422 wrong_kind.
func (s *server) buildingOf(id, kind string) (shared.Building, error) {
	building, ok := s.Shared.Buildings[id]
	if !ok {
		return building, apierr.New(http.StatusNotFound, "unknown_building", nil)
	}
	if building.Kind != kind {
		return building, apierr.New(http.StatusUnprocessableEntity, "wrong_kind", nil)
	}
	return building, nil
}

// refused is what a refusal of the game or the shops answers: 409 with its code, and retry_after when a visit came too
// soon; anything else is no refusal (an error 500). The shops answer 404 for an unknown item (shop).
func refused(ctx context.Context, doing string, err error, shop bool) error {
	var soon *game.TooSoon
	if errors.As(err, &soon) {
		return apierr.New(http.StatusConflict, "too_soon", map[string]any{"retry_after": soon.RetryAfter})
	}
	var refusal *game.Refused
	if errors.As(err, &refusal) {
		status := http.StatusConflict
		if shop && refusal.Code == "unknown" {
			status = http.StatusNotFound
		}
		return apierr.New(status, refusal.Code, nil)
	}
	return apierr.Failed(ctx, doing, err)
}

type stateOutput struct{ Body game.State }

type visitInput struct {
	Body struct {
		Building string `json:"building" maxLength:"40"`
		Stars    int64  `json:"stars" minimum:"0" maximum:"100000"`
		Key      string `json:"key" minLength:"1" maxLength:"64"`
	}
}

type visitOutput struct {
	Body struct {
		State          game.State `json:"state"`
		GoalReachedNow bool       `json:"goal_reached_now"`
		Stickers       []string   `json:"stickers"`
	}
}

type freeVisitInput struct {
	Body struct {
		Building string `json:"building" maxLength:"40"`
		Key      string `json:"key" minLength:"1" maxLength:"64"`
	}
}

type playInput = freeVisitInput

type playOutput struct {
	Body struct {
		State game.State `json:"state"`
	}
}

type playTimeInput struct {
	Body struct {
		Seconds int64 `json:"seconds" minimum:"1" maximum:"3600"`
	}
}

type seenInput struct {
	Body struct {
		IDs []string `json:"ids" maxItems:"100"`
	}
}

type logbookInput struct {
	Before string `query:"before" pattern:"^[0-9]{4}-[0-9]{2}-[0-9]{2}$"`
	Days   int    `query:"days" default:"7" minimum:"1" maximum:"31"`
}

// registerGame adds the routes of the game: the state of the player, visits, rounds, play time, stickers and the logbook.
func (s *server) registerGame() {
	register(s, s.behind(huma.Operation{
		OperationID: "state", Method: http.MethodGet, Path: "/api/state",
	}, false), func(ctx context.Context, _ *struct{}) (*stateOutput, error) {
		state, err := game.Get(ctx, s.DB, int64(auth.PersonFrom(ctx).ID))
		if err != nil {
			return nil, apierr.Failed(ctx, "the state", err)
		}
		return &stateOutput{state}, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "visit", Method: http.MethodPost, Path: "/api/visits",
	}, false), func(ctx context.Context, in *visitInput) (*visitOutput, error) {
		id := int64(auth.PersonFrom(ctx).ID)
		building, err := s.buildingOf(in.Body.Building, "earn")
		if err != nil {
			return nil, err
		}
		now, reached, err := game.Visit(ctx, s.DB, id, building, in.Body.Stars, in.Body.Key)
		if err != nil {
			return nil, refused(ctx, "the visit", err, false)
		}
		earned, err := s.stickers.Award(ctx, id)
		if err != nil {
			return nil, apierr.Failed(ctx, "the stickers", err)
		}
		out := &visitOutput{}
		out.Body.State, out.Body.GoalReachedNow, out.Body.Stickers = now, reached, earned
		return out, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "free-visit", Method: http.MethodPost, Path: "/api/free-visits",
	}, false), func(ctx context.Context, in *freeVisitInput) (*struct{ Body map[string][]string }, error) {
		id := int64(auth.PersonFrom(ctx).ID)
		building, err := s.buildingOf(in.Body.Building, "free")
		if err != nil {
			return nil, err
		}
		if err := game.FreeVisit(ctx, s.DB, id, building, in.Body.Key); err != nil {
			return nil, refused(ctx, "the visit", err, false)
		}
		earned, err := s.stickers.Award(ctx, id)
		if err != nil {
			return nil, apierr.Failed(ctx, "the stickers", err)
		}
		return &struct{ Body map[string][]string }{map[string][]string{"stickers": earned}}, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "stickers", Method: http.MethodGet, Path: "/api/stickers",
	}, false), func(ctx context.Context, _ *struct{}) (*struct{ Body []stickers.Held }, error) {
		id := int64(auth.PersonFrom(ctx).ID)
		// History from before a sticker existed counts: whatever is earned by now is given here
		if _, err := s.stickers.Award(ctx, id); err != nil {
			return nil, apierr.Failed(ctx, "the stickers", err)
		}
		listed, err := s.stickers.Listing(ctx, id)
		if err != nil {
			return nil, apierr.Failed(ctx, "the stickers", err)
		}
		return &struct{ Body []stickers.Held }{listed}, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "stickers-seen", Method: http.MethodPost, Path: "/api/stickers/seen",
	}, false), func(ctx context.Context, in *seenInput) (*struct{ Body map[string]bool }, error) {
		if err := s.stickers.MarkSeen(ctx, int64(auth.PersonFrom(ctx).ID), in.Body.IDs); err != nil {
			return nil, apierr.Failed(ctx, "the stickers", err)
		}
		return &struct{ Body map[string]bool }{map[string]bool{"ok": true}}, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "logbook", Method: http.MethodGet, Path: "/api/logbook",
	}, false), func(ctx context.Context, in *logbookInput) (*struct{ Body []stickers.Day }, error) {
		var before *string
		if in.Before != "" {
			before = &in.Before
		}
		days, err := s.stickers.Logbook(ctx, int64(auth.PersonFrom(ctx).ID), before, in.Days)
		if err != nil {
			return nil, apierr.Failed(ctx, "the logbook", err)
		}
		return &struct{ Body []stickers.Day }{days}, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "play", Method: http.MethodPost, Path: "/api/plays",
	}, false), func(ctx context.Context, in *playInput) (*playOutput, error) {
		building, err := s.buildingOf(in.Body.Building, "play")
		if err != nil {
			return nil, err
		}
		now, err := game.Play(ctx, s.DB, int64(auth.PersonFrom(ctx).ID), building, in.Body.Key)
		if err != nil {
			return nil, refused(ctx, "the round", err, false)
		}
		out := &playOutput{}
		out.Body.State = now
		return out, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "playtime", Method: http.MethodPost, Path: "/api/playtime",
	}, false), func(ctx context.Context, in *playTimeInput) (*stateOutput, error) {
		now, err := game.AddPlayTime(ctx, s.DB, int64(auth.PersonFrom(ctx).ID), in.Body.Seconds)
		if err != nil {
			return nil, apierr.Failed(ctx, "the play time", err)
		}
		return &stateOutput{now}, nil
	})
}
