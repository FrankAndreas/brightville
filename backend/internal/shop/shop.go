// Package shop is what the two shops share (stage 8): the Kleiderladen (wardrobe) and the Möbelhaus (room) sell by the same
// rules, and one purchase a day counts across both. Learn first; play time is no reason to refuse; saved Stars pay two
// for one (Pay); a key so a purchase sent twice buys once. It holds the shelf and money rules of outfits.py and
// furniture.py, too.
package shop

import (
	"context"
	"database/sql"
	"errors"

	"github.com/frankandreas/brightville/backend-go/internal/clock"
	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/db/q"
	"github.com/frankandreas/brightville/backend-go/internal/game"
	"github.com/frankandreas/brightville/backend-go/internal/shared"
)

// ToOpen is the number of owned add-ons from the shelf above that opens a shelf.
const ToOpen = 2

// ShelfOpenIn is the shops' shelf rule, for any catalogue (a shelf for each id): shelf 1 from the start, each further one
// once two of the catalogue's things from the shelf above are owned. Other catalogues and gifts don't count.
func ShelfOpenIn(shelfOf map[string]int, shelf int, owned []string) bool {
	if shelf == 1 {
		return true
	}
	count := 0
	for _, id := range owned {
		if s, ok := shelfOf[id]; ok && s == shelf-1 {
			count++
		}
	}
	return count >= ToOpen
}

// ShelfOpen is the clothes' shelves for a child of this level: only that level's things count (gifts never).
func ShelfOpen(data *shared.Data, shelf int, owned []string, level string) bool {
	shelfOf := map[string]int{}
	for _, o := range data.Outfits {
		if o.Level == level && o.Price != nil && o.Shelf != nil {
			shelfOf[o.ID] = *o.Shelf
		}
	}
	return ShelfOpenIn(shelfOf, shelf, owned)
}

// FurnitureShelfOpen: two pieces from the shelf above open the next; clothes don't count.
func FurnitureShelfOpen(data *shared.Data, shelf int, owned []string) bool {
	shelfOf := map[string]int{}
	for _, p := range data.Furniture {
		shelfOf[p.ID] = p.Shelf
	}
	return ShelfOpenIn(shelfOf, shelf, owned)
}

// paired: savings count in pairs: a lone saved Star left over counts like a new one, so it isn't worth nothing for good.
func paired(savings int64) int64 { return savings - savings%2 }

// ShopMoney is what she can spend in the shop: saved Stars count half, Stars earned since count fully.
func ShopMoney(stars, savings int64) int64 {
	saved := paired(savings)
	return saved/2 + (stars - saved)
}

// Pay pays from the savings first, two saved Stars per price Star, the rest from Stars earned since. It returns the new
// (stars, savings), ok false when it isn't enough.
func Pay(price, stars, savings int64) (newStars, newSavings int64, ok bool) {
	saved := paired(savings)
	fromSavings := min(saved/2, price)
	rest := price - fromSavings
	if rest > stars-saved {
		return 0, 0, false
	}
	return stars - 2*fromSavings - rest, saved - 2*fromSavings, true
}

// Offer is what a shop sells: found (or refused with unknown, not_for_sale, owned) inside the purchase's transaction.
type Offer struct {
	ItemID string
	Price  int64
	// ShelfOK: its shelf is open
	ShelfOK bool
	// Record writes what was bought (and puts it on or in place); the Stars are taken by Purchase
	Record func(ctx context.Context, tx *q.Queries) error
}

// BoughtToday tells whether anything was bought today, in either shop.
func BoughtToday(ctx context.Context, qs *q.Queries, personID int64) (bool, error) {
	return qs.BoughtToday(ctx, q.BoughtTodayParams{PersonID: personID, At: clock.Today()})
}

// Purchase buys itemID, as offer finds it, all in one transaction. Refused (game.Refused) by the offer, then with locked,
// bought_today, shelf_locked, poor; key_used for a key that stands for something else (another day, another item, a
// visit). The same key today, for the same item, buys once.
func Purchase(
	ctx context.Context, conn *sql.DB, personID int64, key, itemID string,
	offer func(tx *q.Queries, now game.State) (Offer, error),
) (game.State, error) {
	var now game.State
	err := db.InTx(ctx, conn, func(tx *q.Queries) error {
		var err error
		if now, err = game.Row(ctx, tx, personID); err != nil {
			return err
		}
		event, err := tx.EventByKey(ctx, q.EventByKeyParams{PersonID: personID, Key: key})
		known := err == nil
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if known && event.Kind == "buy" && event.Building == itemID && game.Day(event.At) == clock.Today() {
			return nil
		}
		if known {
			return &game.Refused{Code: "key_used"}
		}
		found, err := offer(tx, now)
		if err != nil {
			return err
		}
		if !now.GoalReached() {
			return &game.Refused{Code: "locked"}
		}
		if bought, err := BoughtToday(ctx, tx, personID); err != nil {
			return err
		} else if bought {
			return &game.Refused{Code: "bought_today"}
		}
		if !found.ShelfOK {
			return &game.Refused{Code: "shelf_locked"}
		}
		stars, savings, ok := Pay(found.Price, now.Stars, now.Savings)
		if !ok {
			return &game.Refused{Code: "poor"}
		}
		taken := now.Stars - stars
		now.Stars, now.Savings = stars, savings
		if err := game.Store(ctx, tx, personID, &now); err != nil {
			return err
		}
		if err := found.Record(ctx, tx); err != nil {
			return err
		}
		return game.Log(ctx, tx, personID, key, "buy", found.ItemID, -taken)
	})
	if err != nil {
		return game.State{}, err
	}
	return now, nil
}
