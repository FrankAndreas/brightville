package api_test

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/game"
	"github.com/frankandreas/brightville/backend-go/internal/wardrobe"
)

// tests/test_wardrobe.py: stage 7 on the server: her look, what she owns and wears, buying in the Kleiderladen (one a day,
// saved Stars counting half) and the gifts that come with stickers. (test_migration_notes_savings is in the db package.)

var look = map[string]any{"body": "#4f8fe8", "hair": "buns", "hairColor": "#6b3b1f", "glasses": "round"}

func lookWith(changes map[string]any) map[string]any {
	l := map[string]any{}
	for k, v := range look {
		l[k] = v
	}
	for k, v := range changes {
		l[k] = v
	}
	return l
}

func wardrobeVisit(b *apitest.Browser, key string) *apitest.Response {
	return visit(b, "school", 10, key)
}

func buy(b *apitest.Browser, item, key string) *apitest.Response {
	if key == "" {
		key = "buy-" + item
	}
	return b.Post("/api/shop/buy", map[string]any{"item": item, "key": key})
}

func owned(b *apitest.Browser) []string {
	got := []string{}
	for _, o := range b.Get("/api/wardrobe").At("owned").([]any) {
		got = append(got, o.(map[string]any)["id"].(string))
	}
	sort.Strings(got)
	return got
}

func TestNoLookUntilSavedThenKept(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	mia.Get("/api/wardrobe").EqualJSON(`{"look": null, "worn": {}, "owned": [], "bought_today": false}`)
	assertStatus(t, mia.Put("/api/look", map[string]any{"look": look}), 200)
	apitest.EqualJSON(t, mustJSON(t, mia.Get("/api/wardrobe").At("look")), string(mustJSON(t, look)))
	assertRefused(t, mia.Put("/api/look", map[string]any{"look": lookWith(map[string]any{"hair": "mohawk"})}), 422, "bad_look")
}

func TestTheNewLooksAreKept(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	l := lookWith(map[string]any{"hair": "short", "glasses": "sunglasses"})
	assertStatus(t, mia.Put("/api/look", map[string]any{"look": l}), 200)
	apitest.EqualJSON(t, mustJSON(t, mia.Get("/api/wardrobe").At("look")), string(mustJSON(t, l)))
	l = lookWith(map[string]any{"hair": "messy", "glasses": "square"})
	assertStatus(t, mia.Put("/api/look", map[string]any{"look": l}), 200)
}

func TestTheLookOptionsMatchThePage(t *testing.T) {
	// The same lists as src/core/look.ts
	if got := wardrobe.LookOptions["hair"]; !reflect.DeepEqual(got, []string{"none", "spiky", "ponytail", "buns", "curly", "short", "messy"}) {
		t.Errorf("hair %v", got)
	}
	if got := wardrobe.LookOptions["glasses"]; !reflect.DeepEqual(got, []string{"none", "round", "star", "heart", "sunglasses", "square"}) {
		t.Errorf("glasses %v", got)
	}
	if got := wardrobe.LookOptions["body"]; len(got) != 8 || got[0] != "#ff9a3c" {
		t.Errorf("body %v", got)
	}
	if got := len(wardrobe.LookOptions["hairColor"]); got != 6 {
		t.Errorf("hairColor %d", got)
	}
}

func TestShopWaitsForTheDailyGoal(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	wardrobeVisit(mia, "a")
	assertRefused(t, buy(mia, "schal", ""), 409, "locked")
	wardrobeVisit(mia, "b")
	assertStatus(t, buy(mia, "schal", ""), 200)
}

func TestPlayTimeUsedUpDoesNotCloseTheShop(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	papa.Put("/api/players/2", map[string]any{"daily_goal": 2, "play_minutes": 5})
	learn(mia, "d")
	mia.Post("/api/playtime", map[string]any{"seconds": 300})
	if got := mia.Get("/api/state").Int("play_seconds"); got != 300 {
		t.Errorf("play_seconds %d", got)
	}
	assertStatus(t, buy(mia, "schal", ""), 200)
}

func TestAPurchaseIsWornAtOnceAndLogged(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	learn(mia, "d")
	answer := buy(mia, "schal", "")
	if answer.Int("state", "stars") != 0 {
		t.Errorf("stars: %s", answer.Body)
	}
	apitest.EqualJSON(t, mustJSON(t, answer.At("wardrobe", "worn")), `{"neck": "schal"}`)
	if answer.At("wardrobe", "owned", 0, "id") != "schal" || answer.At("wardrobe", "owned", 0, "how") != "bought" {
		t.Errorf("owned: %s", answer.Body)
	}
	if answer.At("wardrobe", "bought_today") != true {
		t.Errorf("bought_today: %s", answer.Body)
	}
	entries := mia.Get("/api/logbook").At(0, "entries").([]any)
	last := entries[len(entries)-1].(map[string]any)
	if last["building"] != "schal" || last["kind"] != "buy" || last["stars"] != float64(-20) {
		t.Errorf("last entry %v", last)
	}
}

func TestOnePurchaseADay(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	learn(mia, "d")
	wardrobeVisit(mia, "c")
	assertStatus(t, buy(mia, "schleife", "k1"), 200)
	assertRefused(t, buy(mia, "kappe", "k2"), 409, "bought_today")
	// The same purchase sent again: nothing taken twice
	again := buy(mia, "schleife", "k1")
	assertStatus(t, again, 200)
	if got := again.Int("state", "stars"); got != 15 {
		t.Errorf("stars %d", got)
	}
}

func TestANewDayAllowsANewPurchase(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	apitest.SetTime(t, "2026-11-12 23:59")
	learn(mia, "one")
	wardrobeVisit(mia, "one-3")
	assertStatus(t, buy(mia, "schleife", "k1"), 200)
	apitest.SetTime(t, "2026-11-13 00:01")
	learn(mia, "two")
	if mia.Get("/api/wardrobe").At("bought_today") != false {
		t.Error("bought_today")
	}
	assertStatus(t, buy(mia, "kappe", "k2"), 200)
}

// TestTwoPurchasesAtOnceBuyOne: two connections of their own, as two workers of the Python app had.
func TestTwoPurchasesAtOnceBuyOne(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	learn(mia, "d")
	wardrobeVisit(mia, "c")
	wardrobeVisit(mia, "d")
	path, err := db.Path()
	if err != nil {
		t.Fatal(err)
	}
	results := make([]string, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i, item := range []string{"schleife", "kappe"} {
		conn, err := db.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		wardrobeOfItsOwn := &wardrobe.Wardrobe{DB: conn, Data: w.Shared}
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := wardrobeOfItsOwn.Buy(t.Context(), 2, item, "k-"+item)
			var refusal *game.Refused
			switch {
			case err == nil:
				results[i] = "ok"
			case asRefused(err, &refusal):
				results[i] = refusal.Code
			default:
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
	if got := stars(mia); got != 40-15 && got != 40-20 {
		t.Errorf("stars %d", got)
	}
}

func TestShelvesOpenWithTwoFromAbove(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	for _, c := range []struct {
		day, item string
		want      int
	}{{"12", "schleife", 200}, {"13", "kleid", 409}, {"14", "kappe", 200}, {"15", "kleid", 200}} {
		apitest.SetTime(t, "2026-11-"+c.day+" 10:00")
		learn(mia, c.day)
		// Stars enough for anything: only the shelves decide (the player's row exists after the first visit)
		setMoney(t, w, 500, 0, 2)
		answer := buy(mia, c.item, "k-"+c.day)
		if answer.Status != c.want {
			t.Fatalf("day %s: %d %s", c.day, answer.Status, answer.Body)
		}
		if c.want == 409 && answer.Code() != "shelf_locked" {
			t.Errorf("day %s: %s", c.day, answer.Body)
		}
	}
}

func TestGiftsAreNotForSaleAndDoNotOpenShelves(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	learn(mia, "d")
	assertRefused(t, buy(mia, "glitzerband", ""), 409, "not_for_sale")
	assertStatus(t, buy(mia, "gibtsnicht", ""), 404)
}

func TestOwningTwiceIsRefused(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	learn(mia, "d")
	buy(mia, "schal", "a")
	apitest.SetTime(t, "2026-11-13 10:00")
	learn(mia, "next")
	assertRefused(t, buy(mia, "schal", "b"), 409, "owned")
}

func TestTooLittleShopMoney(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	learn(mia, "d")
	setMoney(t, w, 30, 30, 2)
	assertRefused(t, buy(mia, "schal", ""), 409, "poor")
}

func TestSavedStarsCountHalf(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	learn(mia, "d")
	setMoney(t, w, 90, 60, 2)
	answer := buy(mia, "schal", "")
	if answer.Int("state", "stars") != 50 || answer.Int("state", "savings") != 20 {
		t.Errorf("%s", answer.Body)
	}
	entries := mia.Get("/api/logbook").At(0, "entries").([]any)
	if got := entries[len(entries)-1].(map[string]any)["stars"]; got != float64(-40) {
		t.Errorf("last entry's stars %v", got)
	}
}

func TestSavingsNeverExceedStars(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	learn(mia, "d")
	setMoney(t, w, 50, 50, 2)
	state := play(mia, "arcade", "p")
	if state.Int("state", "stars") != 47 || state.Int("state", "savings") != 47 {
		t.Errorf("%s", state.Body)
	}
}

func TestParentStarChangeClampsSavings(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	learn(mia, "d")
	setMoney(t, w, 80, 60, 2)
	if got := papa.Put("/api/players/2", map[string]any{"daily_goal": 2, "play_minutes": nil, "stars": 30}).Int("savings"); got != 30 {
		t.Errorf("savings %d", got)
	}
	if got := papa.Put("/api/players/2", map[string]any{"daily_goal": 2, "play_minutes": nil, "stars": 100}).Int("savings"); got != 30 {
		t.Errorf("savings %d", got)
	}
}

func TestWornMustBeOwnedAndInItsPlace(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	learn(mia, "d")
	buy(mia, "schal", "")
	for _, c := range []struct {
		body string
		want string
	}{
		{`{"worn": {"head": "krone", "neck": null}}`, `{}`},
		{`{"worn": {"head": "schal", "back": "weg"}}`, `{}`},
		{`{"worn": {"neck": "schal"}}`, `{"neck": "schal"}`},
	} {
		answer := mia.Send(rawRequest(t, "PUT", "/api/worn", c.body, mia))
		apitest.EqualJSON(t, mustJSON(t, answer.At("worn")), c.want)
	}
}

func TestStickerGiftsArriveWithAndAfterTheSticker(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	for i := 0; i < 10; i++ {
		apitest.SetTime(t, fmt.Sprintf("2026-11-%02d 10:00", 10+i))
		wardrobeVisit(mia, fmt.Sprintf("v%d", i))
	}
	if !hasID(stickerIDs(mia), "sternensammler") {
		t.Error("no sternensammler")
	}
	var gift map[string]any
	for _, o := range mia.Get("/api/wardrobe").At("owned").([]any) {
		if o.(map[string]any)["id"] == "glitzerband" {
			gift = o.(map[string]any)
		}
	}
	if gift == nil || gift["how"] != "gift" {
		t.Errorf("gift %v", gift)
	}
}

func TestAStickerFromBeforeBringsItsGiftOnTheNextVisit(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	if _, err := w.DB.Exec(
		"INSERT INTO stickers (person_id, sticker_id, earned_at, seen) VALUES (2, 'tanzstern', ?, 1)",
		"2026-11-01T10:00:00+01:00"); err != nil {
		t.Fatal(err)
	}
	mia.Get("/api/stickers")
	if !hasID(owned(mia), "discokette") {
		t.Errorf("owned %v", owned(mia))
	}
}

func TestParentsSeeSavingsAndOwned(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	learn(mia, "d")
	buy(mia, "schal", "")
	row := playerRow(papa, 2)
	if !reflect.DeepEqual(row["owned"], []any{"schal"}) || row["savings"] != float64(0) {
		t.Errorf("row %v", row)
	}
}

func playerRow(papa *apitest.Browser, id int) map[string]any {
	for _, r := range papa.Get("/api/players").List() {
		if r.(map[string]any)["id"] == float64(id) {
			return r.(map[string]any)
		}
	}
	return nil
}

func TestIdsTheCatalogueNoLongerHasAreLeftOut(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	learn(mia, "d")
	buy(mia, "schal", "")
	if _, err := w.DB.Exec("INSERT INTO outfits (person_id, item_id, how, got_at)" +
		" VALUES (2, 'gibtsnicht', 'bought', '2026-11-01T10:00:00')"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.DB.Exec(`UPDATE looks SET worn = '{"neck": "schal", "head": "gibtsnicht"}' WHERE person_id = 2`); err != nil {
		t.Fatal(err)
	}
	state := mia.Get("/api/wardrobe")
	if got := owned(mia); !reflect.DeepEqual(got, []string{"schal"}) {
		t.Errorf("owned %v", got)
	}
	apitest.EqualJSON(t, mustJSON(t, state.At("worn")), `{"neck": "schal"}`)
	if got := playerRow(papa, 2)["owned"]; !reflect.DeepEqual(got, []any{"schal"}) {
		t.Errorf("owned for the parents %v", got)
	}
}

func TestALookIsCheckedForItsShapeBeforeItIsRead(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	answer := mia.Put("/api/look", map[string]any{"look": lookWith(map[string]any{"hair": strings.Repeat("x", 10_000)})})
	assertStatus(t, answer, 422)
	// Refused by the request's shape, not after reading it all
	if _, isList := answer.Detail().([]any); !isList {
		t.Errorf("detail is no list: %s", answer.Body)
	}
	assertStatus(t, mia.Put("/api/look", map[string]any{"look": lookWith(map[string]any{"extra": 1})}), 422)
}

func TestAKeyFromSomethingElseTodayBuysNothingAndSaysSo(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	learn(mia, "d")
	assertRefused(t, buy(mia, "schal", "d-1"), 409, "key_used")
	if got := owned(mia); len(got) != 0 {
		t.Errorf("owned %v", got)
	}
}

func buyOn(t *testing.T, w *apitest.World, mia *apitest.Browser, day, item string) *apitest.Response {
	t.Helper()
	// A purchase on its own day (one a day), after the day's learning, with money enough
	apitest.SetTime(t, "2026-11-"+day+" 10:00")
	learn(mia, "d"+day)
	setMoney(t, w, 500, 0, 2)
	return buy(mia, item, "k"+day)
}

func TestHisRangeOnlyAtOberstufe(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	learn(mia, "d")
	setMoney(t, w, 200, 0, 2)
	assertRefused(t, buy(mia, "hoodie", ""), 409, "not_for_level")
	oberstufe(t, papa, "2")
	learn(mia, "o")
	setMoney(t, w, 200, 0, 2)
	assertRefused(t, buy(mia, "kleid", ""), 409, "not_for_level")
	if got := stars(mia); got != 200 {
		t.Errorf("stars %d", got)
	}
	assertStatus(t, buy(mia, "hoodie", ""), 200)
	if !hasID(owned(mia), "hoodie") {
		t.Errorf("owned %v", owned(mia))
	}
}

func TestHisShelvesCountOnlyHisItems(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	assertStatus(t, buyOn(t, w, mia, "13", "kappe"), 200)
	assertStatus(t, buyOn(t, w, mia, "14", "schal"), 200)
	oberstufe(t, papa, "2")
	assertRefused(t, buyOn(t, w, mia, "15", "kopfhoerer"), 409, "shelf_locked")
	assertStatus(t, buy(mia, "baseballkappe", "k15b"), 200)
	assertStatus(t, buyOn(t, w, mia, "16", "hoodie"), 200)
	assertStatus(t, buyOn(t, w, mia, "17", "kopfhoerer"), 200)
	// Her things he owns are still his, and can be worn
	assertStatus(t, mia.Put("/api/worn", map[string]any{"worn": map[string]any{"head": "kappe", "neck": "schal"}}), 200)
	worn := mia.Get("/api/wardrobe").At("worn").(map[string]any)
	if worn["head"] != "kappe" || worn["neck"] != "schal" {
		t.Errorf("worn %v", worn)
	}
}

func TestAPurchaseSentAgainAfterALevelChangeStillCountsOnce(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	learn(mia, "d")
	setMoney(t, w, 200, 0, 2)
	assertStatus(t, buy(mia, "schal", "same"), 200)
	oberstufe(t, papa, "2")
	again := buy(mia, "schal", "same")
	assertStatus(t, again, 200)
	if got := owned(mia); !reflect.DeepEqual(got, []string{"schal"}) {
		t.Errorf("owned %v", got)
	}
	if got := again.Int("state", "stars"); got != 180 {
		t.Errorf("stars %d", got)
	}
}
