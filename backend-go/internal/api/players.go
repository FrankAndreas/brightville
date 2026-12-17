package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/frankandreas/brightville/backend-go/internal/apierr"
	"github.com/frankandreas/brightville/backend-go/internal/auth"
	"github.com/frankandreas/brightville/backend-go/internal/game"
	"github.com/frankandreas/brightville/backend-go/internal/people"
	"github.com/frankandreas/brightville/backend-go/internal/stickers"
)

type PlayerPath struct {
	PersonID int64 `path:"person_id"`
}

type rulesInput struct {
	PlayerPath
	Body struct {
		DailyGoal int64 `json:"daily_goal" minimum:"1" maximum:"5"`
		// Required, but null is no limit
		PlayMinutes *int64 `json:"play_minutes" minimum:"5" maximum:"180"`
		// Left out (or null): the Stars stay as they are, with whatever was earned since the page was opened
		Stars *int64 `json:"stars,omitempty" nullable:"true" minimum:"0" maximum:"9999"`
		// Left out (or null): the level stays
		Level *string `json:"level,omitempty" nullable:"true" enum:"kindergarten,oberstufe"`
	}
}

type diaryOutput struct {
	Body struct {
		Days     []stickers.Day  `json:"days"`
		Stickers []stickers.Held `json:"stickers"`
	}
}

type diaryInput struct {
	PlayerPath
	Days int `query:"days" default:"7" minimum:"1" maximum:"31"`
}

// knownPlayer brings the people up to date (auth.RefreshPeople) and says whether the person may play: 404 unknown_person.
func (s *server) knownPlayer(ctx context.Context, id int64) error {
	if err := s.Auth.RefreshPeople(ctx, auth.RequestFrom(ctx)); err != nil {
		return err
	}
	active, err := people.IsActive(ctx, s.DB, int(id))
	if err != nil {
		return apierr.Failed(ctx, "the people", err)
	}
	if !active {
		return apierr.New(http.StatusNotFound, "unknown_person", nil)
	}
	return nil
}

// registerPlayers adds the parents' routes: who may play with their numbers, their settings, and a child's diary.
func (s *server) registerPlayers() {
	register(s, s.behind(huma.Operation{
		OperationID: "players", Method: http.MethodGet, Path: "/api/players",
	}, true), func(ctx context.Context, _ *struct{}) (*struct{ Body []people.Listed }, error) {
		if err := s.Auth.RefreshPeople(ctx, auth.RequestFrom(ctx)); err != nil {
			return nil, err
		}
		listed, err := people.Listing(ctx, s.DB, s.wardrobe, s.room)
		if err != nil {
			return nil, apierr.Failed(ctx, "the people", err)
		}
		return &struct{ Body []people.Listed }{listed}, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "set-rules", Method: http.MethodPut, Path: "/api/players/{person_id}",
	}, true), func(ctx context.Context, in *rulesInput) (*stateOutput, error) {
		if err := s.knownPlayer(ctx, in.PersonID); err != nil {
			return nil, err
		}
		now, err := game.SetRules(ctx, s.DB, in.PersonID, game.Rules{
			DailyGoal: in.Body.DailyGoal, PlayMinutes: in.Body.PlayMinutes, Stars: in.Body.Stars, Level: in.Body.Level,
		})
		if err != nil {
			return nil, apierr.Failed(ctx, "the settings", err)
		}
		return &stateOutput{now}, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "diary", Method: http.MethodGet, Path: "/api/players/{person_id}/diary",
	}, true), func(ctx context.Context, in *diaryInput) (*diaryOutput, error) {
		// A child's last days and stickers, for the parents' page. Reading it marks nothing as seen.
		if err := s.knownPlayer(ctx, in.PersonID); err != nil {
			return nil, err
		}
		out := &diaryOutput{}
		var err error
		if _, err = s.stickers.Award(ctx, in.PersonID); err != nil {
			return nil, apierr.Failed(ctx, "the stickers", err)
		}
		if out.Body.Days, err = s.stickers.Logbook(ctx, in.PersonID, nil, in.Days); err != nil {
			return nil, apierr.Failed(ctx, "the logbook", err)
		}
		if out.Body.Stickers, err = s.stickers.Listing(ctx, in.PersonID); err != nil {
			return nil, apierr.Failed(ctx, "the stickers", err)
		}
		return out, nil
	})
}
