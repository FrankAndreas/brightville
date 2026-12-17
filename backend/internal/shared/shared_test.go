package shared_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/shared"
)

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

// tests/test_stickers.py: test_the_catalogue_names_only_rules_and_buildings_that_exist
func TestTheCatalogueNamesOnlyRulesAndBuildingsThatExist(t *testing.T) {
	data := load(t)
	seen := map[string]bool{}
	for _, s := range data.Stickers {
		seen[s.ID] = true
		if s.Emoji == "" || s.Name == "" || s.Says == "" {
			t.Errorf("%s: emoji, name and says must be there", s.ID)
		}
		r := s.Rule
		count := 0
		for _, set := range []bool{r.Visits != nil, r.Different != nil, r.Streak != nil, r.GoalDays != nil, r.Stars != nil} {
			if set {
				count++
			}
		}
		if count != 1 {
			t.Errorf("%s: %d rules", s.ID, count)
		}
		for _, b := range r.Buildings {
			if _, known := data.Buildings[b]; !known {
				t.Errorf("%s: unknown building %s", s.ID, b)
			}
		}
	}
	if len(data.Stickers) != 17 || len(seen) != 17 {
		t.Errorf("%d stickers, %d different", len(data.Stickers), len(seen))
	}
}

// tests/test_cooldown.py: test_every_earning_building_has_a_pace
func TestEveryEarningBuildingHasAPace(t *testing.T) {
	for _, b := range load(t).Buildings {
		if b.Kind == "earn" && b.MinSecondsPerStar <= 0 {
			t.Errorf("%s has no pace", b.ID)
		}
	}
}

var ranges = map[int][2]int{1: {15, 25}, 2: {40, 60}, 3: {90, 120}}

// tests/test_outfit_rules.py: test_prices_within_each_shelf_and_gifts_for_existing_stickers
func TestPricesWithinEachShelfAndGiftsForExistingStickers(t *testing.T) {
	data := load(t)
	stickers := map[string]bool{}
	for _, s := range data.Stickers {
		stickers[s.ID] = true
	}
	kindergarten, oberstufe := 0, 0
	for _, o := range data.Outfits {
		if !shared.In(shared.Places, o.Place) {
			t.Errorf("%s: place %s", o.ID, o.Place)
		}
		if o.Sticker != nil {
			if !stickers[*o.Sticker] || o.Price != nil || o.Shelf != nil {
				t.Errorf("%s: a gift needs an existing sticker and no price or shelf", o.ID)
			}
		} else {
			r := ranges[*o.Shelf]
			if *o.Price < r[0] || *o.Price > r[1] {
				t.Errorf("%s: price %d", o.ID, *o.Price)
			}
			if o.Level == "kindergarten" {
				kindergarten++
			}
		}
		if o.Level == "oberstufe" {
			oberstufe++
		}
	}
	if kindergarten != 15 || oberstufe != 11 {
		t.Errorf("%d for kindergarten, %d for oberstufe", kindergarten, oberstufe)
	}
	if got := data.GiftFor("sternensammler"); got == nil || got.ID != "glitzerband" {
		t.Errorf("gift for sternensammler: %v", got)
	}
	if data.Outfit("gibtsnicht") != nil {
		t.Error("an outfit that isn't")
	}
}

// tests/test_furniture_rules.py
func TestEveryPieceOnAKnownSpotPricedWithinItsShelfSixToAShelf(t *testing.T) {
	data := load(t)
	perShelf := map[int]int{}
	for _, p := range data.Furniture {
		if !shared.In(shared.Spots, p.Spot) {
			t.Errorf("%s: spot %s", p.ID, p.Spot)
		}
		r := ranges[p.Shelf]
		if p.Price < r[0] || p.Price > r[1] {
			t.Errorf("%s: price %d", p.ID, p.Price)
		}
		perShelf[p.Shelf]++
	}
	for shelf := 1; shelf <= 3; shelf++ {
		if perShelf[shelf] != 6 {
			t.Errorf("shelf %d has %d", shelf, perShelf[shelf])
		}
	}
	if p := data.Piece("holzbett"); p == nil || p.Spot != "bett" {
		t.Errorf("holzbett: %v", p)
	}
	if data.Piece("gibtsnicht") != nil {
		t.Error("a piece that isn't")
	}
}

func TestNoIdTheClothesUse(t *testing.T) {
	data := load(t)
	clothes := map[string]bool{}
	for _, o := range data.Outfits {
		clothes[o.ID] = true
	}
	for _, p := range data.Furniture {
		if clothes[p.ID] {
			t.Errorf("%s is a piece and a piece of clothing", p.ID)
		}
	}
}

// What is not in the tests of Python: the start is refused for a file that is missing or broken.
func TestAMissingOrBrokenFileRefusesTheStart(t *testing.T) {
	source, err := shared.Find(".")
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(dir string){
		"missing": func(dir string) { os.Remove(filepath.Join(dir, "outfits.json")) },
		"not JSON": func(dir string) {
			os.WriteFile(filepath.Join(dir, "stickers.json"), []byte("[{"), 0o644)
		},
		"no kind": func(dir string) {
			os.WriteFile(filepath.Join(dir, "buildings.json"), []byte(`[{"id": "school"}]`), 0o644)
		},
		"a rule without buildings": func(dir string) {
			os.WriteFile(filepath.Join(dir, "stickers.json"),
				[]byte(`[{"id": "a", "emoji": "x", "name": "n", "for": "f", "rule": {"visits": 3}}]`), 0o644)
		},
		"not a list": func(dir string) { os.WriteFile(filepath.Join(dir, "furniture.json"), []byte(`{}`), 0o644) },
		"a ladder without a window": func(dir string) {
			os.WriteFile(filepath.Join(dir, "ladders.json"), []byte(`[{"id": "zaehlen", "misses": 1}]`), 0o644)
		},
		"no boxes": func(dir string) { os.Remove(filepath.Join(dir, "vocab", "boxes.json")) },
		"days short of the last box": func(dir string) {
			os.WriteFile(filepath.Join(dir, "vocab", "boxes.json"), []byte(`{"days": [1, 2], "maxBox": 5}`), 0o644)
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "vocab"), 0o755); err != nil {
				t.Fatal(err)
			}
			for _, file := range []string{"buildings", "stickers", "outfits", "furniture", "ladders", "vocab/boxes"} {
				raw, err := os.ReadFile(filepath.Join(source, file+".json"))
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, file+".json"), raw, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			change(dir)
			if _, err := shared.Load(dir); err == nil || !strings.Contains(err.Error(), "shared") {
				t.Errorf("Load: %v", err)
			}
		})
	}
}

func TestTheFilesOfTheSharedFolderAreRead(t *testing.T) {
	data := load(t)
	if len(data.Buildings) != 23 || len(data.Outfits) != 30 || len(data.Furniture) != 18 {
		t.Errorf("%d buildings, %d outfits, %d pieces", len(data.Buildings), len(data.Outfits), len(data.Furniture))
	}
	if len(data.Ladders) != 7 || data.Ladders[0] != (shared.Ladder{ID: "zaehlen", Window: 6, Misses: 1}) {
		t.Errorf("ladders %+v", data.Ladders)
	}
	if data.Boxes.MaxBox != 5 || len(data.Boxes.Days) != 6 || data.Boxes.Days[5] != 32 {
		t.Errorf("boxes %+v", data.Boxes)
	}
	trommel := data.Buildings["trommelhaus"]
	if !trommel.Oberstufe || *trommel.OberstufeMaxStars != 15 || *trommel.OberstufeMinSecondsPerStar != 2 ||
		trommel.MinSecondsPerStar != 3 {
		t.Errorf("trommelhaus: %+v", trommel)
	}
	if reimhaus := data.Buildings["reimhaus"]; !reimhaus.Oberstufe || reimhaus.OberstufeMaxStars != nil {
		t.Errorf("reimhaus: %+v", reimhaus)
	}
	if arcade := data.Buildings["arcade"]; arcade.Kind != "play" || arcade.Cost != 3 {
		t.Errorf("arcade: %+v", arcade)
	}
}
