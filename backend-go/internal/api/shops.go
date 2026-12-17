package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/frankandreas/brightville/backend-go/internal/apierr"
	"github.com/frankandreas/brightville/backend-go/internal/auth"
	"github.com/frankandreas/brightville/backend-go/internal/game"
	"github.com/frankandreas/brightville/backend-go/internal/pyjson"
	"github.com/frankandreas/brightville/backend-go/internal/room"
	"github.com/frankandreas/brightville/backend-go/internal/wardrobe"
)

// maxIDLength: a place, a spot or an item id is a short word (the catalogues' longest id is under 20 letters).
const maxIDLength = 40

// changesSchema is an object of at most `most` ids and nulls, with ids of at most maxIDLength characters (the keys are
// checked by checkKeys).
func changesSchema(most int) *huma.Schema {
	length := maxIDLength
	return &huma.Schema{
		Type: huma.TypeObject, MaxProperties: &most,
		AdditionalProperties: &huma.Schema{Type: huma.TypeString, Nullable: true, MaxLength: &length},
	}
}

// checkKeys refuses a key longer than maxIDLength characters, as a Pydantic dict's key type would.
func checkKeys(c pyjson.Changes, prefix *huma.PathBuffer) []error {
	var errs []error
	for _, key := range c.Keys {
		if len([]rune(key)) > maxIDLength {
			errs = append(errs, &huma.ErrorDetail{
				Message: "String should have at most 40 characters", Location: prefix.With(key),
			})
		}
	}
	return errs
}

// wornChanges is what a page puts on or takes off, place by place: at most 8 of them.
type wornChanges struct{ pyjson.Changes }

func (wornChanges) Schema(huma.Registry) *huma.Schema { return changesSchema(8) }
func (c *wornChanges) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return checkKeys(c.Changes, prefix)
}

// placedChanges is what a page puts in place or takes away, spot by spot: at most 10 of them.
type placedChanges struct{ pyjson.Changes }

func (placedChanges) Schema(huma.Registry) *huma.Schema { return changesSchema(10) }
func (c *placedChanges) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	return checkKeys(c.Changes, prefix)
}

// lookFields is her look's shape, refused before it is read in full; the values are checked by wardrobe.SaveLook. It takes
// no other keys (Pydantic's extra="forbid").
type lookFields struct {
	Body      string `json:"body" maxLength:"16"`
	Hair      string `json:"hair" maxLength:"16"`
	HairColor string `json:"hairColor" maxLength:"16"`
	Glasses   string `json:"glasses" maxLength:"16"`
}

func (lookFields) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	schema.Extensions = map[string]any{refuseUnknown: true}
	return schema
}

type lookInput struct {
	Body struct {
		Look lookFields `json:"look"`
	}
}

type wornInput struct {
	Body struct {
		Worn wornChanges `json:"worn"`
	}
}

type buyInput struct {
	Body struct {
		Item string `json:"item" maxLength:"40"`
		Key  string `json:"key" minLength:"1" maxLength:"64"`
	}
}

type placedInput struct {
	Body struct {
		Placed placedChanges `json:"placed"`
	}
}

type shopOutput struct {
	Body struct {
		State    game.State      `json:"state"`
		Wardrobe wardrobe.Closet `json:"wardrobe"`
	}
}

type moebelOutput struct {
	Body struct {
		State game.State      `json:"state"`
		Room  room.Furnishing `json:"room"`
	}
}

type wardrobeOutput struct{ Body wardrobe.Closet }

type roomOutput struct{ Body room.Furnishing }

// registerShops adds the Kleiderladen (the wardrobe, her look) and the Möbelhaus (her room).
func (s *server) registerShops() {
	register(s, s.behind(huma.Operation{
		OperationID: "wardrobe", Method: http.MethodGet, Path: "/api/wardrobe",
	}, false), func(ctx context.Context, _ *struct{}) (*wardrobeOutput, error) {
		id := int64(auth.PersonFrom(ctx).ID)
		// Gifts for stickers from before the shop came arrive on the first look
		if _, err := s.wardrobe.GiveGifts(ctx, id); err != nil {
			return nil, apierr.Failed(ctx, "the gifts", err)
		}
		return s.wardrobeState(ctx, id)
	})

	register(s, s.behind(huma.Operation{
		OperationID: "look", Method: http.MethodPut, Path: "/api/look",
	}, false), func(ctx context.Context, in *lookInput) (*wardrobeOutput, error) {
		id := int64(auth.PersonFrom(ctx).ID)
		look := wardrobe.Look(in.Body.Look)
		if err := s.wardrobe.SaveLook(ctx, id, look); err != nil {
			if err == wardrobe.ErrBadLook {
				return nil, apierr.New(http.StatusUnprocessableEntity, "bad_look", nil)
			}
			return nil, apierr.Failed(ctx, "the look", err)
		}
		return s.wardrobeState(ctx, id)
	})

	register(s, s.behind(huma.Operation{
		OperationID: "worn", Method: http.MethodPut, Path: "/api/worn",
	}, false), func(ctx context.Context, in *wornInput) (*wardrobeOutput, error) {
		id := int64(auth.PersonFrom(ctx).ID)
		if err := s.wardrobe.Wear(ctx, id, in.Body.Worn.Changes); err != nil {
			return nil, apierr.Failed(ctx, "what she wears", err)
		}
		return s.wardrobeState(ctx, id)
	})

	register(s, s.behind(huma.Operation{
		OperationID: "shop-buy", Method: http.MethodPost, Path: "/api/shop/buy",
	}, false), func(ctx context.Context, in *buyInput) (*shopOutput, error) {
		id := int64(auth.PersonFrom(ctx).ID)
		now, err := s.wardrobe.Buy(ctx, id, in.Body.Item, in.Body.Key)
		if err != nil {
			return nil, refused(ctx, "the purchase", err, true)
		}
		state, err := s.wardrobe.State(ctx, id)
		if err != nil {
			return nil, apierr.Failed(ctx, "the wardrobe", err)
		}
		out := &shopOutput{}
		out.Body.State, out.Body.Wardrobe = now, state
		return out, nil
	})

	register(s, s.behind(huma.Operation{
		OperationID: "room", Method: http.MethodGet, Path: "/api/room",
	}, false), func(ctx context.Context, _ *struct{}) (*roomOutput, error) {
		return s.roomState(ctx, int64(auth.PersonFrom(ctx).ID))
	})

	register(s, s.behind(huma.Operation{
		OperationID: "room-placed", Method: http.MethodPut, Path: "/api/room/placed",
	}, false), func(ctx context.Context, in *placedInput) (*roomOutput, error) {
		id := int64(auth.PersonFrom(ctx).ID)
		if err := s.room.Place(ctx, id, in.Body.Placed.Changes); err != nil {
			return nil, apierr.Failed(ctx, "her room", err)
		}
		return s.roomState(ctx, id)
	})

	register(s, s.behind(huma.Operation{
		OperationID: "moebel-buy", Method: http.MethodPost, Path: "/api/moebel/buy",
	}, false), func(ctx context.Context, in *buyInput) (*moebelOutput, error) {
		id := int64(auth.PersonFrom(ctx).ID)
		now, err := s.room.Buy(ctx, id, in.Body.Item, in.Body.Key)
		if err != nil {
			return nil, refused(ctx, "the purchase", err, true)
		}
		state, err := s.room.State(ctx, id)
		if err != nil {
			return nil, apierr.Failed(ctx, "her room", err)
		}
		out := &moebelOutput{}
		out.Body.State, out.Body.Room = now, state
		return out, nil
	})
}

func (s *server) wardrobeState(ctx context.Context, id int64) (*wardrobeOutput, error) {
	state, err := s.wardrobe.State(ctx, id)
	if err != nil {
		return nil, apierr.Failed(ctx, "the wardrobe", err)
	}
	return &wardrobeOutput{state}, nil
}

func (s *server) roomState(ctx context.Context, id int64) (*roomOutput, error) {
	state, err := s.room.State(ctx, id)
	if err != nil {
		return nil, apierr.Failed(ctx, "her room", err)
	}
	return &roomOutput{state}, nil
}
