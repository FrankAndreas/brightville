// Package room is her room (stage 8): the furniture she owns and what stands on each spot, and buying in the Möbelhaus
// (room.py; shop.go has the Kleiderladen's rules, one purchase a day across both shops).
package room

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/frankandreas/brightville/backend-go/internal/clock"
	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/db/q"
	"github.com/frankandreas/brightville/backend-go/internal/game"
	"github.com/frankandreas/brightville/backend-go/internal/pyjson"
	"github.com/frankandreas/brightville/backend-go/internal/shared"
	"github.com/frankandreas/brightville/backend-go/internal/shop"
)

// Room is the Möbelhaus of the database, with the catalogue of furniture.
type Room struct {
	DB   *sql.DB
	Data *shared.Data
}

// OwnedPiece is a piece she has.
type OwnedPiece struct {
	ID    string `json:"id"`
	GotAt string `json:"got_at"`
}

// Furnishing is what the page shows.
type Furnishing struct {
	Placed      *pyjson.Map  `json:"placed"`
	Owned       []OwnedPiece `json:"owned"`
	BoughtToday bool         `json:"bought_today"`
}

// ownedRows are her pieces in the order she got them, only those the catalogue still has (an id that left it stays in the
// table, unused).
func (r *Room) ownedRows(ctx context.Context, qs *q.Queries, personID int64) ([]OwnedPiece, error) {
	rows, err := qs.OwnedFurniture(ctx, personID)
	if err != nil {
		return nil, err
	}
	owned := []OwnedPiece{}
	for _, row := range rows {
		if r.Data.Piece(row.ItemID) != nil {
			owned = append(owned, OwnedPiece{row.ItemID, row.GotAt})
		}
	}
	return owned, nil
}

// OwnedIDs are her pieces' ids.
func (r *Room) OwnedIDs(ctx context.Context, qs *q.Queries, personID int64) ([]string, error) {
	rows, err := r.ownedRows(ctx, qs, personID)
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids, err
}

// stored is what was written down for her room; a value that isn't a JSON object (broken by hand) counts as an empty room.
func stored(ctx context.Context, qs *q.Queries, personID int64) (*pyjson.Map, error) {
	text, err := qs.RoomPlaced(ctx, personID)
	if errors.Is(err, sql.ErrNoRows) {
		return pyjson.NewMap(), nil
	}
	if err != nil {
		return nil, err
	}
	if m, ok := pyjson.ParseMap(text); ok {
		return m, nil
	}
	return pyjson.NewMap(), nil
}

// placed is what stands where: only owned, known pieces, each on its own spot.
func (r *Room) placed(ctx context.Context, qs *q.Queries, personID int64, mine []string) (*pyjson.Map, error) {
	all, err := stored(ctx, qs, personID)
	if err != nil {
		return nil, err
	}
	placed := pyjson.NewMap()
	for _, spot := range all.Keys() {
		itemID, _ := all.Get(spot)
		if p := r.Data.Piece(itemID); p != nil && slices.Contains(mine, itemID) && p.Spot == spot {
			placed.Set(spot, itemID)
		}
	}
	return placed, nil
}

func store(ctx context.Context, qs *q.Queries, personID int64, placed *pyjson.Map) error {
	return qs.UpsertRoom(ctx, q.UpsertRoomParams{PersonID: personID, Placed: placed.Dumps()})
}

// State is her room: what stands where, what she owns, and whether she bought today.
func (r *Room) State(ctx context.Context, personID int64) (Furnishing, error) {
	qs := q.New(r.DB)
	rows, err := r.ownedRows(ctx, qs, personID)
	if err != nil {
		return Furnishing{}, err
	}
	mine := make([]string, 0, len(rows))
	for _, row := range rows {
		mine = append(mine, row.ID)
	}
	placed, err := r.placed(ctx, qs, personID, mine)
	if err != nil {
		return Furnishing{}, err
	}
	bought, err := shop.BoughtToday(ctx, qs, personID)
	return Furnishing{placed, rows, bought}, err
}

// Place puts a piece on its spot, or (null) takes it away, spot by spot. Only owned pieces, each on its own spot.
func (r *Room) Place(ctx context.Context, personID int64, changes pyjson.Changes) error {
	return db.InTx(ctx, r.DB, func(tx *q.Queries) error {
		mine, err := r.OwnedIDs(ctx, tx, personID)
		if err != nil {
			return err
		}
		placed, err := r.placed(ctx, tx, personID, mine)
		if err != nil {
			return err
		}
		for _, spot := range changes.Keys {
			if !slices.Contains(shared.Spots, spot) {
				continue
			}
			itemID := changes.Values[spot]
			if itemID == nil {
				placed.Delete(spot)
				continue
			}
			if p := r.Data.Piece(*itemID); p != nil && p.Spot == spot && slices.Contains(mine, *itemID) {
				placed.Set(spot, *itemID)
			}
		}
		return store(ctx, tx, personID, placed)
	})
}

// Buy buys a piece in the Möbelhaus and puts it on its spot (what stood there stays hers). Refused with unknown, owned,
// then as shop.Purchase.
func (r *Room) Buy(ctx context.Context, personID int64, itemID, key string) (game.State, error) {
	offer := func(tx *q.Queries, now game.State) (shop.Offer, error) {
		p := r.Data.Piece(itemID)
		if p == nil {
			return shop.Offer{}, &game.Refused{Code: "unknown"}
		}
		mine, err := r.OwnedIDs(ctx, tx, personID)
		if err != nil {
			return shop.Offer{}, err
		}
		if slices.Contains(mine, itemID) {
			return shop.Offer{}, &game.Refused{Code: "owned"}
		}
		spot := p.Spot
		return shop.Offer{
			ItemID: itemID, Price: int64(p.Price), ShelfOK: shop.FurnitureShelfOpen(r.Data, p.Shelf, mine),
			Record: func(ctx context.Context, tx *q.Queries) error {
				if err := tx.InsertFurniture(ctx, q.InsertFurnitureParams{
					PersonID: personID, ItemID: itemID, GotAt: clock.Stamp(),
				}); err != nil {
					return err
				}
				// The pieces as they are now, the new one among them
				mine, err := r.OwnedIDs(ctx, tx, personID)
				if err != nil {
					return err
				}
				placed, err := r.placed(ctx, tx, personID, mine)
				if err != nil {
					return err
				}
				placed.Set(spot, itemID)
				return store(ctx, tx, personID, placed)
			},
		}, nil
	}
	return shop.Purchase(ctx, r.DB, personID, key, itemID, offer)
}
