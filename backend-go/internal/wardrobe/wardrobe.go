// Package wardrobe is a child's character (stage 7): her look, the add-ons she owns and wears, and buying in the Kleiderladen
// (wardrobe.py).
//
// Buying follows "learn first" like a round of play, but play time is no reason to refuse: the shop isn't a game.
// One add-on a day; saved Stars count half (shop.Pay). Gifts come with stickers (GiveGifts).
package wardrobe

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/frankandreas/brightville/backend-go/internal/clock"
	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/db/q"
	"github.com/frankandreas/brightville/backend-go/internal/game"
	"github.com/frankandreas/brightville/backend-go/internal/pyjson"
	"github.com/frankandreas/brightville/backend-go/internal/shared"
	"github.com/frankandreas/brightville/backend-go/internal/shop"
)

// LookOptions are the same lists as src/core/look.ts: a look with anything else is refused.
var LookOptions = map[string][]string{
	"body":      {"#ff9a3c", "#4f8fe8", "#4bd37b", "#e86fb0", "#a58bf0", "#f2c230", "#3cc8c8", "#ff6b6b"},
	"hair":      {"none", "spiky", "ponytail", "buns", "curly", "short", "messy"},
	"hairColor": {"#6b3b1f", "#222222", "#f2c94c", "#d4572a", "#4f8fe8", "#ff8fc8"},
	"glasses":   {"none", "round", "star", "heart", "sunglasses", "square"},
}

// Look is a child's look. The order of its fields is the order it is stored in.
type Look struct {
	Body      string `json:"body"`
	Hair      string `json:"hair"`
	HairColor string `json:"hairColor"`
	Glasses   string `json:"glasses"`
}

// ErrBadLook is a look with a value that isn't one of the options.
var ErrBadLook = errors.New("bad_look")

// Valid tells whether every value of the look is one of its options.
func (l Look) Valid() bool {
	return slices.Contains(LookOptions["body"], l.Body) && slices.Contains(LookOptions["hair"], l.Hair) &&
		slices.Contains(LookOptions["hairColor"], l.HairColor) && slices.Contains(LookOptions["glasses"], l.Glasses)
}

// Wardrobe is the Kleiderladen of the database, with the catalogue of add-ons.
type Wardrobe struct {
	DB   *sql.DB
	Data *shared.Data
}

// OwnedOutfit is an add-on she has.
type OwnedOutfit struct {
	ID    string `json:"id"`
	How   string `json:"how"`
	GotAt string `json:"got_at"`
}

// Closet is what the page shows.
type Closet struct {
	// Look is null until one is saved
	Look        any           `json:"look"`
	Worn        *pyjson.Map   `json:"worn"`
	Owned       []OwnedOutfit `json:"owned"`
	BoughtToday bool          `json:"bought_today"`
}

// row is her look (as stored) and what she wears: only add-ons the catalogue still has, each in its own place: a renamed
// or removed id breaks no screen.
func (w *Wardrobe) row(ctx context.Context, qs *q.Queries, personID int64) (look string, worn *pyjson.Map, err error) {
	row, err := qs.LookRow(ctx, personID)
	if errors.Is(err, sql.ErrNoRows) {
		return "null", pyjson.NewMap(), nil
	}
	if err != nil {
		return "", nil, err
	}
	stored, ok := pyjson.ParseMap(row.Worn)
	if !ok {
		return "", nil, fmt.Errorf("what she wears is no JSON object: %q", row.Worn)
	}
	worn = pyjson.NewMap()
	for _, place := range stored.Keys() {
		itemID, _ := stored.Get(place)
		if o := w.Data.Outfit(itemID); o != nil && o.Place == place {
			worn.Set(place, itemID)
		}
	}
	return row.Look, worn, nil
}

func store(ctx context.Context, qs *q.Queries, personID int64, look string, worn *pyjson.Map) error {
	return qs.UpsertLook(ctx, q.UpsertLookParams{PersonID: personID, Look: look, Worn: worn.Dumps()})
}

// OwnedIDs are her add-ons the catalogue still has (kept by id: an id that left it stays in the table, unused).
func (w *Wardrobe) OwnedIDs(ctx context.Context, qs *q.Queries, personID int64) ([]string, error) {
	rows, err := qs.OwnedOutfits(ctx, personID)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, r := range rows {
		if w.Data.Outfit(r.ItemID) != nil {
			ids = append(ids, r.ItemID)
		}
	}
	return ids, nil
}

func (w *Wardrobe) state(ctx context.Context, qs *q.Queries, personID int64) (Closet, error) {
	look, worn, err := w.row(ctx, qs, personID)
	if err != nil {
		return Closet{}, err
	}
	state := Closet{Worn: worn, Owned: []OwnedOutfit{}}
	if err := json.Unmarshal([]byte(look), &state.Look); err != nil {
		return Closet{}, fmt.Errorf("her look is no JSON: %w", err)
	}
	rows, err := qs.OwnedOutfits(ctx, personID)
	if err != nil {
		return Closet{}, err
	}
	for _, r := range rows {
		if w.Data.Outfit(r.ItemID) != nil {
			state.Owned = append(state.Owned, OwnedOutfit{r.ItemID, r.How, r.GotAt})
		}
	}
	if state.BoughtToday, err = shop.BoughtToday(ctx, qs, personID); err != nil {
		return Closet{}, err
	}
	return state, nil
}

// State is her look, what she wears and owns, and whether she bought today.
func (w *Wardrobe) State(ctx context.Context, personID int64) (Closet, error) {
	return w.state(ctx, q.New(w.DB), personID)
}

// SaveLook keeps a look: ErrBadLook when a value isn't one of the options.
func (w *Wardrobe) SaveLook(ctx context.Context, personID int64, look Look) error {
	if !look.Valid() {
		return ErrBadLook
	}
	stored := pyjson.NewMap()
	stored.Set("body", look.Body)
	stored.Set("hair", look.Hair)
	stored.Set("hairColor", look.HairColor)
	stored.Set("glasses", look.Glasses)
	return db.InTx(ctx, w.DB, func(tx *q.Queries) error {
		_, worn, err := w.row(ctx, tx, personID)
		if err != nil {
			return err
		}
		return store(ctx, tx, personID, stored.Dumps(), worn)
	})
}

// Wear puts on or (null) takes off, place by place. Only known places, owned add-ons, each in its own place.
func (w *Wardrobe) Wear(ctx context.Context, personID int64, changes pyjson.Changes) error {
	return db.InTx(ctx, w.DB, func(tx *q.Queries) error {
		look, worn, err := w.row(ctx, tx, personID)
		if err != nil {
			return err
		}
		mine, err := w.OwnedIDs(ctx, tx, personID)
		if err != nil {
			return err
		}
		for _, place := range changes.Keys {
			if !slices.Contains(shared.Places, place) {
				continue
			}
			itemID := changes.Values[place]
			if itemID == nil {
				worn.Delete(place)
				continue
			}
			if item := w.Data.Outfit(*itemID); item != nil && item.Place == place && slices.Contains(mine, *itemID) {
				worn.Set(place, *itemID)
			}
		}
		return store(ctx, tx, personID, look, worn)
	})
}

// Buy buys one add-on and puts it on. Refused (game.Refused) with: unknown, not_for_sale, not_for_level (the other
// child's range), owned, then as shop.Purchase (locked, bought_today, shelf_locked, poor, key_used). The same key today
// buys once.
func (w *Wardrobe) Buy(ctx context.Context, personID int64, itemID, key string) (game.State, error) {
	offer := func(tx *q.Queries, now game.State) (shop.Offer, error) {
		item := w.Data.Outfit(itemID)
		if item == nil {
			return shop.Offer{}, &game.Refused{Code: "unknown"}
		}
		if item.Price == nil || item.Shelf == nil {
			return shop.Offer{}, &game.Refused{Code: "not_for_sale"}
		}
		if item.Level != now.Level {
			return shop.Offer{}, &game.Refused{Code: "not_for_level"}
		}
		mine, err := w.OwnedIDs(ctx, tx, personID)
		if err != nil {
			return shop.Offer{}, err
		}
		if slices.Contains(mine, itemID) {
			return shop.Offer{}, &game.Refused{Code: "owned"}
		}
		place := item.Place
		return shop.Offer{
			ItemID: itemID, Price: int64(*item.Price), ShelfOK: shop.ShelfOpen(w.Data, *item.Shelf, mine, now.Level),
			Record: func(ctx context.Context, tx *q.Queries) error {
				if err := tx.InsertBoughtOutfit(ctx, q.InsertBoughtOutfitParams{
					PersonID: personID, ItemID: itemID, GotAt: clock.Stamp(),
				}); err != nil {
					return err
				}
				look, worn, err := w.row(ctx, tx, personID)
				if err != nil {
					return err
				}
				worn.Set(place, itemID)
				return store(ctx, tx, personID, look, worn)
			},
		}, nil
	}
	return shop.Purchase(ctx, w.DB, personID, key, itemID, offer)
}

// GiveGifts gives the add-ons that come with the stickers she has and doesn't own yet, and returns them sorted. Asked
// often: writes only when due. The write finishes when the client hangs up.
func (w *Wardrobe) GiveGifts(ctx context.Context, personID int64) ([]string, error) {
	qs := q.New(w.DB)
	have, err := qs.StickerIDs(ctx, personID)
	if err != nil {
		return nil, err
	}
	mine, err := w.OwnedIDs(ctx, qs, personID)
	if err != nil {
		return nil, err
	}
	due := []string{}
	for _, stickerID := range have {
		if gift := w.Data.GiftFor(stickerID); gift != nil && !slices.Contains(mine, gift.ID) && !slices.Contains(due, gift.ID) {
			due = append(due, gift.ID)
		}
	}
	if len(due) == 0 {
		return []string{}, nil
	}
	slices.Sort(due)
	at := clock.Stamp()
	write := context.WithoutCancel(ctx)
	err = db.InTx(write, w.DB, func(tx *q.Queries) error {
		for _, itemID := range due {
			if err := tx.InsertGiftOutfit(write, q.InsertGiftOutfitParams{PersonID: personID, ItemID: itemID, GotAt: at}); err != nil {
				return err
			}
		}
		return nil
	})
	return due, err
}
