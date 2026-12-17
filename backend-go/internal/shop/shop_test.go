package shop_test

import (
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/shared"
	"github.com/frankandreas/brightville/backend-go/internal/shop"
)

// tests/test_outfit_rules.py and tests/test_furniture_rules.py: the shops' rules, the same cases as src/core/outfits.test.ts
// and src/core/furniture.test.ts, so page and server agree.

func load(t *testing.T) *shared.Data {
	t.Helper()
	dir, err := shared.Find(".")
	if err != nil {
		t.Fatal(err)
	}
	data, err := shared.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestAShelfOpensWithTwoFromTheShelfAboveAndGiftsDoNotCount(t *testing.T) {
	d := load(t)
	for _, c := range []struct {
		shelf int
		owned []string
		want  bool
	}{
		{1, nil, true},
		{2, []string{"schleife"}, false},
		{2, []string{"schleife", "kappe"}, true},
		{2, []string{"schleife", "glitzerband"}, false},
		{3, []string{"schleife", "kappe"}, false},
		{3, []string{"schleife", "kappe", "kleid", "umhang"}, true},
	} {
		if got := shop.ShelfOpen(d, c.shelf, c.owned, "kindergarten"); got != c.want {
			t.Errorf("shelf %d with %v: %v", c.shelf, c.owned, got)
		}
	}
}

func TestOnlyTheChildsOwnRangeOpensAShelf(t *testing.T) {
	d := load(t)
	if shop.ShelfOpen(d, 2, []string{"kappe", "schal"}, "oberstufe") {
		t.Error("her things open his shelf")
	}
	if !shop.ShelfOpen(d, 2, []string{"baseballkappe", "hoodie"}, "oberstufe") {
		t.Error("his things don't open his shelf")
	}
	if shop.ShelfOpen(d, 2, []string{"baseballkappe", "hoodie"}, "kindergarten") {
		t.Error("his things open her shelf")
	}
}

func TestSavedStarsCountHalf(t *testing.T) {
	for _, c := range []struct{ stars, savings, want int64 }{
		{90, 60, 60}, {10, 0, 10}, {1, 1, 1},
		// A lone saved Star left over counts like a new one: it isn't worth nothing for good
		{21, 1, 21},
	} {
		if got := shop.ShopMoney(c.stars, c.savings); got != c.want {
			t.Errorf("ShopMoney(%d, %d) = %d, want %d", c.stars, c.savings, got, c.want)
		}
	}
}

func TestPayingTakesSavingsFirstTwoForOne(t *testing.T) {
	for _, c := range []struct {
		price, stars, savings int64
		wantStars, wantSaved  int64
		ok                    bool
	}{
		{20, 90, 60, 50, 20, true},
		{20, 21, 1, 1, 0, true},
		{20, 41, 21, 11, 0, true},
		{20, 19, 0, 0, 0, false},
		{100, 150, 150, 0, 0, false},
		{20, 40, 30, 5, 0, true},
	} {
		stars, saved, ok := shop.Pay(c.price, c.stars, c.savings)
		if ok != c.ok || stars != c.wantStars || saved != c.wantSaved {
			t.Errorf("Pay(%d, %d, %d) = %d, %d, %v", c.price, c.stars, c.savings, stars, saved, ok)
		}
	}
}

func TestFurnitureShelvesOpenWithTwoFromAboveAndClothesDoNotCount(t *testing.T) {
	d := load(t)
	for _, c := range []struct {
		shelf int
		owned []string
		want  bool
	}{
		{1, nil, true},
		{2, []string{"sonnenbild"}, false},
		{2, []string{"sonnenbild", "kaktus"}, true},
		{2, []string{"sonnenbild", "schal"}, false},
		{3, []string{"sonnenbild", "kaktus", "einhornbild", "zeltbett"}, true},
	} {
		if got := shop.FurnitureShelfOpen(d, c.shelf, c.owned); got != c.want {
			t.Errorf("shelf %d with %v: %v", c.shelf, c.owned, got)
		}
	}
	if shop.ShelfOpen(d, 2, []string{"sonnenbild", "kaktus"}, "kindergarten") {
		t.Error("furniture opens a clothes shelf")
	}
}
