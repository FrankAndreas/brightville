package people

import (
	"context"
	"database/sql"

	"github.com/frankandreas/brightville/backend-go/internal/db/q"
	"github.com/frankandreas/brightville/backend-go/internal/game"
	"github.com/frankandreas/brightville/backend-go/internal/room"
	"github.com/frankandreas/brightville/backend-go/internal/wardrobe"
)

// Listed is someone who may play, with their numbers of today. The JSON is what the parents' page reads.
type Listed struct {
	ID    int     `json:"id"`
	Name  string  `json:"name"`
	Role  string  `json:"role"`
	Color *string `json:"color"`
	game.State
	Owned     []string `json:"owned"`
	Furniture []string `json:"furniture"`
}

// Listing is everyone who may play, with their numbers of today: children first, then by name.
func Listing(ctx context.Context, conn *sql.DB, w *wardrobe.Wardrobe, r *room.Room) ([]Listed, error) {
	qs := q.New(conn)
	rows, err := qs.ActivePeople(ctx)
	if err != nil {
		return nil, err
	}
	listed := make([]Listed, 0, len(rows))
	for _, row := range rows {
		item := Listed{ID: int(row.ID), Name: row.Name, Role: row.Role}
		if row.Color.Valid {
			item.Color = &row.Color.String
		}
		if item.State, err = game.Row(ctx, qs, row.ID); err != nil {
			return nil, err
		}
		if item.Owned, err = w.OwnedIDs(ctx, qs, row.ID); err != nil {
			return nil, err
		}
		if item.Furniture, err = r.OwnedIDs(ctx, qs, row.ID); err != nil {
			return nil, err
		}
		listed = append(listed, item)
	}
	return listed, nil
}
