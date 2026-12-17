// Package people is the copy of who may play: refreshed from the hub (or LOCAL_PEOPLE), never deleted from, so Stars
// survive someone being taken out of the app and put back (people.py).
package people

import (
	"context"
	"database/sql"

	"github.com/frankandreas/family-hub/go/hub"

	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/db/q"
	"github.com/frankandreas/brightville/backend-go/internal/local"
)

// Person is someone who may play. The JSON is what /api/me gives (asdict). Color is null when the hub has none.
type Person struct {
	ID    int     `json:"id"`
	Name  string  `json:"name"`
	Role  string  `json:"role"`
	Color *string `json:"color"`
}

func (p Person) IsParent() bool { return p.Role == "PARENT" }

// FromHub is the hub's person (no colour: null).
func FromHub(p hub.Person) Person {
	person := Person{ID: p.ID, Name: p.Name, Role: p.Role}
	if p.Color != "" {
		person.Color = &p.Color
	}
	return person
}

// FromLocal is a person of LOCAL_PEOPLE.
func FromLocal(p local.Person) Person {
	return Person{ID: p.ID, Name: p.Name, Role: p.Role, Color: &p.Color}
}

func upsert(ctx context.Context, tx *q.Queries, p Person) error {
	color := sql.NullString{}
	if p.Color != nil {
		color = sql.NullString{String: *p.Color, Valid: true}
	}
	return tx.UpsertPerson(ctx, q.UpsertPersonParams{ID: int64(p.ID), Name: p.Name, Role: p.Role, Color: color})
}

// Remember notes the person who just came in, when they are new here or changed in the hub.
func Remember(ctx context.Context, conn *sql.DB, p Person) error {
	row, err := q.New(conn).PersonRow(ctx, int64(p.ID))
	if err == nil && row.Name == p.Name && row.Role == p.Role && row.Active == 1 &&
		row.Color.Valid == (p.Color != nil) && (p.Color == nil || row.Color.String == *p.Color) {
		return nil
	}
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	return db.InTx(ctx, conn, func(tx *q.Queries) error { return upsert(ctx, tx, p) })
}

// ReplaceAll is everyone who may play right now; the others are hidden and keep their Stars.
func ReplaceAll(ctx context.Context, conn *sql.DB, everyone []Person) error {
	return db.InTx(ctx, conn, func(tx *q.Queries) error {
		if err := tx.HideEveryone(ctx); err != nil {
			return err
		}
		for _, p := range everyone {
			if err := upsert(ctx, tx, p); err != nil {
				return err
			}
		}
		return nil
	})
}

// IsActive tells whether the person may play now.
func IsActive(ctx context.Context, conn *sql.DB, id int) (bool, error) {
	return q.New(conn).PersonIsActive(ctx, int64(id))
}
