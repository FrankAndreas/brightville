package api_test

import (
	"database/sql"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/room"
	"github.com/frankandreas/brightville/backend-go/internal/wardrobe"
)

// tests/test_room.py: stage 8 on the server: her room, placing furniture on its spots, buying it in the Möbelhaus (one
// purchase a day across both shops, saved Stars counting half, furniture shelves of their own). (Its migration test is in
// the db package.)

func moebel(b *apitest.Browser, item, key string) *apitest.Response {
	if key == "" {
		key = "m-" + item
	}
	return b.Post("/api/moebel/buy", map[string]any{"item": item, "key": key})
}

func TestAnEmptyRoomUntilSomethingIsBought(t *testing.T) {
	w := apitest.New(t)
	w.As("Mia").Get("/api/room").EqualJSON(`{"placed": {}, "owned": [], "bought_today": false}`)
}

func TestBuyingPlacesThePieceAndLogsIt(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	learn(mia, "d")
	setMoney(t, w, 100, 0, 2)
	answer := moebel(mia, "holzbett", "")
	if got := answer.Int("state", "stars"); got != 75 {
		t.Errorf("stars %d", got)
	}
	apitest.EqualJSON(t, mustJSON(t, answer.At("room", "placed")), `{"bett": "holzbett"}`)
	if answer.At("room", "owned", 0, "id") != "holzbett" || len(answer.At("room", "owned").([]any)) != 1 {
		t.Errorf("owned: %s", answer.Body)
	}
	entries := mia.Get("/api/logbook").At(0, "entries").([]any)
	entry := entries[len(entries)-1].(map[string]any)
	if entry["building"] != "holzbett" || entry["kind"] != "buy" || entry["stars"] != float64(-25) {
		t.Errorf("entry %v", entry)
	}
}

func TestOnePurchaseADayAcrossBothShops(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	learn(mia, "d")
	wardrobeVisit(mia, "d-3")
	assertStatus(t, mia.Post("/api/shop/buy", map[string]any{"item": "schal", "key": "c1"}), 200)
	assertRefused(t, moebel(mia, "kaktus", ""), 409, "bought_today")
	if mia.Get("/api/room").At("bought_today") != true {
		t.Error("bought_today")
	}
	apitest.SetTime(t, "2026-11-13 10:00")
	learn(mia, "next")
	assertStatus(t, moebel(mia, "kaktus", ""), 200)
	if mia.Get("/api/wardrobe").At("bought_today") != true {
		t.Error("bought_today in the wardrobe")
	}
	assertRefused(t, mia.Post("/api/shop/buy", map[string]any{"item": "kappe", "key": "c2"}), 409, "bought_today")
}

func TestFurnitureShelvesIgnoreClothes(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	for _, c := range []struct{ day, item string }{{"12", "schal"}, {"13", "kappe"}} {
		apitest.SetTime(t, "2026-11-"+c.day+" 10:00")
		learn(mia, c.day)
		setMoney(t, w, 500, 0, 2)
		assertStatus(t, mia.Post("/api/shop/buy", map[string]any{"item": c.item, "key": "k" + c.day}), 200)
	}
	apitest.SetTime(t, "2026-11-14 10:00")
	learn(mia, "14")
	setMoney(t, w, 500, 0, 2)
	assertRefused(t, moebel(mia, "einhornbild", ""), 409, "shelf_locked")
}

func TestSavedStarsCountHalfForFurnitureToo(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	learn(mia, "d")
	setMoney(t, w, 90, 60, 2)
	state := moebel(mia, "kaktus", "")
	if state.Int("state", "stars") != 60 || state.Int("state", "savings") != 30 {
		t.Errorf("%s", state.Body)
	}
}

func TestSwappingPiecesOnASpot(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	for _, c := range []struct{ day, item string }{{"12", "holzbett"}, {"13", "sonnenbild"}, {"14", "zeltbett"}} {
		apitest.SetTime(t, "2026-11-"+c.day+" 10:00")
		learn(mia, c.day)
		setMoney(t, w, 500, 0, 2)
		assertStatus(t, moebel(mia, c.item, "k"+c.day), 200)
	}
	if got := mia.Get("/api/room").At("placed", "bett"); got != "zeltbett" {
		t.Errorf("bett %v", got)
	}
	placed := mia.Put("/api/room/placed", map[string]any{"placed": map[string]any{"bett": "holzbett"}}).At("placed")
	apitest.EqualJSON(t, mustJSON(t, placed), `{"bett": "holzbett", "bild": "sonnenbild"}`)
	placed = mia.Put("/api/room/placed", map[string]any{"placed": map[string]any{"bild": nil}}).At("placed")
	apitest.EqualJSON(t, mustJSON(t, placed), `{"bett": "holzbett"}`)
	got := []string{}
	for _, o := range mia.Get("/api/room").At("owned").([]any) {
		got = append(got, o.(map[string]any)["id"].(string))
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, []string{"holzbett", "sonnenbild", "zeltbett"}) {
		t.Errorf("owned %v", got)
	}
}

func TestPlacedMustBeOwnedAndKnown(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	learn(mia, "d")
	moebel(mia, "kaktus", "")
	// Not owned, on the wrong spot, unknown, an unknown spot: all left out
	for _, change := range []map[string]any{{"bett": "burgbett"}, {"bett": "kaktus"}, {"pflanze": "gibtsnicht"}, {"dach": "kaktus"}} {
		placed := mia.Put("/api/room/placed", map[string]any{"placed": change}).At("placed")
		apitest.EqualJSON(t, mustJSON(t, placed), `{"pflanze": "kaktus"}`)
	}
	if _, err := w.DB.Exec(`UPDATE rooms SET placed = '{"pflanze": "kaktus", "bild": "weg"}' WHERE person_id = 2`); err != nil {
		t.Fatal(err)
	}
	if _, err := w.DB.Exec("INSERT INTO furniture (person_id, item_id, got_at) VALUES (2, 'weg', '2026-11-01T10:00:00')"); err != nil {
		t.Fatal(err)
	}
	state := mia.Get("/api/room")
	apitest.EqualJSON(t, mustJSON(t, state.At("placed")), `{"pflanze": "kaktus"}`)
	if len(state.At("owned").([]any)) != 1 || state.At("owned", 0, "id") != "kaktus" {
		t.Errorf("owned: %s", state.Body)
	}
}

func TestUnknownPiecesAndUsedKeysBuyNothing(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	learn(mia, "d")
	assertStatus(t, moebel(mia, "gibtsnicht", ""), 404)
	assertRefused(t, moebel(mia, "kaktus", "d-1"), 409, "key_used")
	assertStatus(t, moebel(mia, "kaktus", "same"), 200)
	again := moebel(mia, "kaktus", "same")
	assertStatus(t, again, 200)
	if got := again.Int("state", "stars"); got != 5 {
		t.Errorf("stars %d", got)
	}
}

func TestPlayTimeUsedUpDoesNotCloseTheMoebelhaus(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	papa.Put("/api/players/2", map[string]any{"daily_goal": 2, "play_minutes": 5})
	learn(mia, "d")
	mia.Post("/api/playtime", map[string]any{"seconds": 300})
	assertStatus(t, moebel(mia, "kaktus", ""), 200)
}

func TestTheMoebelhausWaitsForTheDailyGoal(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	visit(mia, "school", 10, "a")
	assertRefused(t, moebel(mia, "kaktus", ""), 409, "locked")
}

func TestParentsSeeHerFurniture(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	learn(mia, "d")
	moebel(mia, "kaktus", "")
	if got := playerRow(papa, 2)["furniture"]; !reflect.DeepEqual(got, []any{"kaktus"}) {
		t.Errorf("furniture %v", got)
	}
}

func TestABrokenStoredRoomCountsAsEmpty(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	learn(mia, "d")
	for _, broken := range []string{"{not json", "[1, 2]", `"bett"`, `{"bett": [1]}`, `{"bett": {"a": 1}}`} {
		if _, err := w.DB.Exec("INSERT INTO rooms (person_id, placed) VALUES (2, ?)"+
			" ON CONFLICT (person_id) DO UPDATE SET placed = excluded.placed", broken); err != nil {
			t.Fatal(err)
		}
		answer := mia.Get("/api/room")
		assertStatus(t, answer, 200)
		apitest.EqualJSON(t, mustJSON(t, answer.At("placed")), `{}`)
	}
	answer := moebel(mia, "kaktus", "")
	apitest.EqualJSON(t, mustJSON(t, answer.At("room", "placed")), `{"pflanze": "kaktus"}`)
}

func TestAKeyUsedTodayForAnotherPieceIsRefused(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	learn(mia, "d")
	assertStatus(t, moebel(mia, "kaktus", "k"), 200)
	assertRefused(t, moebel(mia, "holzbett", "k"), 409, "key_used")
	assertRefused(t, mia.Post("/api/shop/buy", map[string]any{"item": "schal", "key": "k"}), 409, "key_used")
}

func TestLongStringsInAPlacementAreRefused(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	assertStatus(t, mia.Put("/api/room/placed", map[string]any{"placed": map[string]any{"bett": strings.Repeat("x", 41)}}), 422)
	assertStatus(t, mia.Put("/api/room/placed", map[string]any{"placed": map[string]any{strings.Repeat("b", 41): nil}}), 422)
}

func TestOnePurchaseInEachShopAtTheSameMomentBuysOnce(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	learn(mia, "d")
	setMoney(t, w, 200, 0, 2)
	path, err := db.Path()
	if err != nil {
		t.Fatal(err)
	}
	buys := []func(conn *sql.DB) error{
		func(conn *sql.DB) error {
			_, err := (&room.Room{DB: conn, Data: w.Shared}).Buy(t.Context(), 2, "kaktus", "race-1")
			return err
		},
		func(conn *sql.DB) error {
			_, err := (&wardrobe.Wardrobe{DB: conn, Data: w.Shared}).Buy(t.Context(), 2, "schal", "race-2")
			return err
		},
	}
	results := make([]string, len(buys))
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i, buyIt := range buys {
		conn, err := db.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			err := buyIt(conn)
			if err == nil {
				results[i] = "ok"
			} else {
				results[i] = err.Error()
			}
		}()
	}
	close(start)
	wg.Wait()
	sort.Strings(results)
	if !reflect.DeepEqual(results, []string{"bought_today", "ok"}) {
		t.Errorf("results %v", results)
	}
	if got := stars(mia); got != 200-15 && got != 200-20 {
		t.Errorf("stars %d", got)
	}
}

func TestLongIdsInWhatSheWearsAreRefused(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	assertStatus(t, mia.Put("/api/worn", map[string]any{"worn": map[string]any{"neck": strings.Repeat("x", 41)}}), 422)
	assertStatus(t, mia.Put("/api/worn", map[string]any{"worn": map[string]any{strings.Repeat("n", 41): nil}}), 422)
}
