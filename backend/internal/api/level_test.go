package api_test

import (
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
)

// tests/test_level.py: the level per child, Kindergarten (as always) or Oberstufe, where only the buildings with Oberstufe
// content open.

func oberstufe(t *testing.T, papa *apitest.Browser, personID string) {
	t.Helper()
	assertStatus(t, papa.Put("/api/players/"+personID,
		map[string]any{"daily_goal": 1, "play_minutes": nil, "level": "oberstufe"}), 200)
}

func levelVisit(b *apitest.Browser, building string, stars int, key string) *apitest.Response {
	return visit(b, building, stars, key)
}

func TestEveryChildStartsAtKindergarten(t *testing.T) {
	w := apitest.New(t)
	if got := w.As("Mia").Get("/api/state").At("level"); got != "kindergarten" {
		t.Errorf("level %v", got)
	}
}

func TestParentSetsLevel(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	oberstufe(t, papa, "2")
	if got := mia.Get("/api/state").At("level"); got != "oberstufe" {
		t.Errorf("level %v", got)
	}
	// Left out, the level stays
	papa.Put("/api/players/2", map[string]any{"daily_goal": 2, "play_minutes": nil})
	if got := mia.Get("/api/state").At("level"); got != "oberstufe" {
		t.Errorf("level %v", got)
	}
	levels := []any{}
	for _, p := range papa.Get("/api/players").List() {
		if p.(map[string]any)["id"] == float64(2) {
			levels = append(levels, p.(map[string]any)["level"])
		}
	}
	if len(levels) != 1 || levels[0] != "oberstufe" {
		t.Errorf("levels %v", levels)
	}
	assertStatus(t, papa.Put("/api/players/2", map[string]any{"daily_goal": 2, "play_minutes": nil, "level": "gymnasium"}), 422)
}

func TestOberstufeSchoolGivesUpTo15(t *testing.T) {
	w := apitest.New(t)
	mia, papa, ben := w.As("Mia"), w.As("Papa"), w.As("Ben")
	oberstufe(t, papa, "2")
	if got := levelVisit(mia, "school", 15, "a").Int("state", "stars"); got != 15 {
		t.Errorf("stars %d", got)
	}
	if got := levelVisit(mia, "school", 20, "b").Int("state", "stars"); got != 30 {
		t.Errorf("stars %d", got)
	}
	if got := levelVisit(ben, "school", 15, "c").Int("state", "stars"); got != 10 {
		t.Errorf("Ben's stars %d", got)
	}
}

func TestSoonBuildingsRefusedAtOberstufe(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	oberstufe(t, papa, "2")
	assertRefused(t, levelVisit(mia, "unterschiede", 3, "r"), 409, "soon")
	assertRefused(t, freeVisit(mia, "ausmalen", "f"), 409, "soon")
	levelVisit(mia, "school", 3, "s")
	assertStatus(t, freeVisit(mia, "malen", "m"), 200)
	assertStatus(t, freeVisit(mia, "haus", "h"), 200)
	// Nothing was counted for the refused ones
	if got := mia.Get("/api/state").Int("visits"); got != 1 {
		t.Errorf("visits %d", got)
	}
}

func TestKindergartenUnchanged(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	assertStatus(t, levelVisit(mia, "reimhaus", 3, "r"), 200)
	assertStatus(t, freeVisit(mia, "ausmalen", "f"), 200)
	assertRefused(t, play(mia, "arcade", "p"), 409, "locked")
}

// opensAtOberstufe: the building answers 200 at Oberstufe with this many Stars in all after asking for 20.
func opensAtOberstufe(t *testing.T, building, key string, want int) {
	t.Helper()
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	oberstufe(t, papa, "2")
	answer := levelVisit(mia, building, 20, key)
	assertStatus(t, answer, 200)
	if got := answer.Int("state", "stars"); got != want {
		t.Errorf("%s: stars %d, want %d", building, got, want)
	}
}

func TestSchreibenAndReimhausOpenAtOberstufe(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	oberstufe(t, papa, "2")
	answer := levelVisit(mia, "schreiben", 20, "s")
	assertStatus(t, answer, 200)
	if got := answer.Int("state", "stars"); got != 15 {
		t.Errorf("stars %d", got)
	}
	answer = levelVisit(mia, "reimhaus", 20, "r")
	assertStatus(t, answer, 200)
	if got := answer.Int("state", "stars"); got != 25 {
		t.Errorf("stars %d", got)
	}
}

func TestMusterOpensAtOberstufe(t *testing.T)     { opensAtOberstufe(t, "muster", "m", 15) }
func TestBibliothekOpensAtOberstufe(t *testing.T) { opensAtOberstufe(t, "bibliothek", "b", 10) }
func TestKalenderOpensAtOberstufe(t *testing.T)   { opensAtOberstufe(t, "kalender", "k", 15) }
func TestSpielweltOpensAtOberstufe(t *testing.T)  { opensAtOberstufe(t, "spielwelt", "w", 10) }

func TestMovementBuildingsOpenAtOberstufe(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	oberstufe(t, papa, "2")
	for _, c := range []struct {
		building, key string
		stars         int
	}{{"yoga", "y", 9}, {"huepfhalle", "h", 18}, {"tanzsaal", "t", 28}} {
		answer := levelVisit(mia, c.building, 20, c.key)
		assertStatus(t, answer, 200)
		if got := answer.Int("state", "stars"); got != c.stars {
			t.Errorf("%s: stars %d, want %d", c.building, got, c.stars)
		}
	}
}

func TestPlayBuildingsOpenAtOberstufe(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	oberstufe(t, papa, "2")
	assertRefused(t, play(mia, "arcade", "early"), 409, "locked")
	levelVisit(mia, "school", 15, "s")
	for _, building := range []string{"arcade", "schlange", "bonbonjagd", "kino", "flatterflug"} {
		if got := play(mia, building, building); got.Status != 200 {
			t.Errorf("%s: %d %s", building, got.Status, got.Body)
		}
	}
}

func TestTrommelhausSpeaksAtOberstufe(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	answer := levelVisit(mia, "trommelhaus", 20, "kg")
	assertStatus(t, answer, 200)
	if got := answer.Int("state", "stars"); got != 10 {
		t.Errorf("stars %d", got)
	}
	oberstufe(t, papa, "2")
	answer = levelVisit(mia, "trommelhaus", 20, "o")
	assertStatus(t, answer, 200)
	if got := answer.Int("state", "stars"); got != 10+15 {
		t.Errorf("stars %d", got)
	}
}

func TestAParentMayTryTheOberstufeAsThemselves(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	me := papa.Get("/api/me").Int("person", "id")
	answer := papa.Put("/api/players/"+itoa(me), map[string]any{"daily_goal": 1, "play_minutes": nil, "level": "oberstufe"})
	assertStatus(t, answer, 200)
	if answer.At("level") != "oberstufe" {
		t.Errorf("%s", answer.Body)
	}
	if got := papa.Get("/api/state").At("level"); got != "oberstufe" {
		t.Errorf("level %v", got)
	}
	// The children's level is their own
	if got := mia.Get("/api/state").At("level"); got != "kindergarten" {
		t.Errorf("Mia's level %v", got)
	}
}
