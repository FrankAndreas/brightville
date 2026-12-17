package api_test

import (
	"fmt"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
	"github.com/frankandreas/brightville/backend-go/internal/films"
)

const filmID = "dQw4w9WgXcQ"

func addFilm(b *apitest.Browser, url, title string) *apitest.Response {
	return b.Post("/api/films", map[string]any{"url": url, "title": title})
}

func TestAParentAddsFilmsAndEveryoneSeesThemInOrder(t *testing.T) {
	w := apitest.New(t)
	papa, mia := w.As("Papa"), w.As("Mia")
	assertStatus(t, addFilm(papa, "https://youtu.be/"+filmID, "Lieder"), 200)
	assertStatus(t, addFilm(papa, "https://www.youtube.com/watch?v=aaaaaaaaaaa", "Tiere"), 200)
	answer := mia.Get("/api/films")
	var got [][2]string
	for i, f := range answer.List() {
		got = append(got, [2]string{f.(map[string]any)["youtube_id"].(string), f.(map[string]any)["title"].(string)})
		if _, ok := answer.At(i, "id").(float64); !ok {
			t.Errorf("id is no number: %v", f)
		}
	}
	if len(got) != 2 || got[0] != [2]string{filmID, "Lieder"} || got[1] != [2]string{"aaaaaaaaaaa", "Tiere"} {
		t.Errorf("films %v", got)
	}
}

func TestABadLinkIsRefusedWithItsOwnCode(t *testing.T) {
	papa := apitest.New(t).As("Papa")
	assertRefused(t, addFilm(papa, "https://vimeo.com/1", "Ein Film"), 422, "not_youtube")
}

func TestTheSameFilmTwiceIsKeptOnce(t *testing.T) {
	papa := apitest.New(t).As("Papa")
	addFilm(papa, "https://youtu.be/"+filmID, "A")
	assertRefused(t, addFilm(papa, "https://www.youtube.com/watch?v="+filmID, "B"), 409, "already_there")
	if got := len(papa.Get("/api/films").List()); got != 1 {
		t.Errorf("%d films", got)
	}
}

func TestAFilmWithoutANameGetsNone(t *testing.T) {
	papa := apitest.New(t).As("Papa")
	addFilm(papa, "https://youtu.be/"+filmID, "  ")
	if got := papa.Get("/api/films").At(0, "title"); got != "" {
		t.Errorf("title %q", got)
	}
}

func TestTheListIsLimited(t *testing.T) {
	papa := apitest.New(t).As("Papa")
	for i := 0; i < films.MaxFilms; i++ {
		assertStatus(t, addFilm(papa, fmt.Sprintf("https://youtu.be/%011d", i), "Ein Film"), 200)
	}
	assertRefused(t, addFilm(papa, "https://youtu.be/"+filmID, "Ein Film"), 409, "too_many")
}

func TestAParentRemovesAFilm(t *testing.T) {
	w := apitest.New(t)
	papa, mia := w.As("Papa"), w.As("Mia")
	addFilm(papa, "https://youtu.be/"+filmID, "Ein Film")
	id := papa.Get("/api/films").Int(0, "id")
	removed := papa.Delete(fmt.Sprintf("/api/films/%d", id))
	assertStatus(t, removed, 200)
	removed.EqualJSON(`{"ok": true}`)
	if got := len(mia.Get("/api/films").List()); got != 0 {
		t.Errorf("%d films", got)
	}
	assertRefused(t, papa.Delete(fmt.Sprintf("/api/films/%d", id)), 404, "unknown_film")
}

func TestChildrenCannotChangeTheList(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	assertRefused(t, addFilm(mia, "https://youtu.be/"+filmID, "Ein Film"), 403, "parents_only")
	addFilm(papa, "https://youtu.be/"+filmID, "Ein Film")
	id := mia.Get("/api/films").Int(0, "id")
	assertRefused(t, mia.Delete(fmt.Sprintf("/api/films/%d", id)), 403, "parents_only")
}

func TestTheFilmListNeedsALogin(t *testing.T) {
	stranger := apitest.New(t).Browser()
	stranger.Headers["X-Requested-With"] = "brightville"
	assertStatus(t, stranger.Get("/api/films"), 401)
}

func TestTheCinemaIsAPlayBuilding(t *testing.T) {
	w := apitest.New(t)
	papa, mia := w.As("Papa"), w.As("Mia")
	addFilm(papa, "https://youtu.be/"+filmID, "Ein Film")
	visit(mia, "school", 5, "v1")
	visit(mia, "school", 5, "v2")
	answer := play(mia, "kino", "k1")
	assertStatus(t, answer, 200)
	if got := answer.Int("state", "stars"); got != 7 {
		t.Errorf("stars %d", got)
	}
}

func TestFilmsHaveALevelAndAreUniquePerLevel(t *testing.T) {
	w := apitest.New(t)
	papa, mia := w.As("Papa"), w.As("Mia")
	if got := addFilm(papa, "https://youtu.be/"+filmID, "Lieder").At("level"); got != "kindergarten" {
		t.Errorf("level %v", got)
	}
	his := papa.Post("/api/films", map[string]any{"url": "https://youtu.be/" + filmID, "title": "Song", "level": "oberstufe"})
	if his.Status != 200 || his.At("level") != "oberstufe" {
		t.Errorf("%d %s", his.Status, his.Body)
	}
	again := papa.Post("/api/films", map[string]any{"url": "https://youtu.be/" + filmID, "title": "X", "level": "oberstufe"})
	if again.Code() != "already_there" {
		t.Errorf("%s", again.Body)
	}
	list := mia.Get("/api/films")
	if list.At(0, "title") != "Lieder" || list.At(0, "level") != "kindergarten" ||
		list.At(1, "title") != "Song" || list.At(1, "level") != "oberstufe" || len(list.List()) != 2 {
		t.Errorf("%s", list.Body)
	}
}

func TestThirtyFilmsPerLevel(t *testing.T) {
	papa := apitest.New(t).As("Papa")
	for i := 0; i < films.MaxFilms; i++ {
		assertStatus(t, addFilm(papa, fmt.Sprintf("https://youtu.be/%011d", i), "Ein Film"), 200)
	}
	if got := addFilm(papa, "https://youtu.be/zzzzzzzzzzz", "").Code(); got != "too_many" {
		t.Errorf("code %q", got)
	}
	other := papa.Post("/api/films", map[string]any{"url": "https://youtu.be/zzzzzzzzzzz", "title": "", "level": "oberstufe"})
	assertStatus(t, other, 200)
}

// The migration tests of Python (the films table, its level and its id counter) are the database tests' (internal/db):
// what the film list needs of them is that a deleted film's id is never given again.
func TestADeletedFilmsIdIsNeverGivenAgain(t *testing.T) {
	papa := apitest.New(t).As("Papa")
	for i := 1; i <= 3; i++ {
		addFilm(papa, fmt.Sprintf("https://youtu.be/%011d", i), "")
	}
	papa.Delete("/api/films/3")
	if got := addFilm(papa, "https://youtu.be/zzzzzzzzzzz", "Neu").Int("id"); got != 4 {
		t.Errorf("id %d", got)
	}
}

// What the page sends beyond the model: the limits of the body, the level, a number for the id.
func TestFilmBodiesAreChecked(t *testing.T) {
	papa := apitest.New(t).As("Papa")
	long := func(n int) string { return fmt.Sprintf("%0*d", n, 0) }
	for name, body := range map[string]map[string]any{
		"url too long":   {"url": "https://youtu.be/" + long(500), "title": ""},
		"title too long": {"url": "https://youtu.be/" + filmID, "title": long(61)},
		"bad level":      {"url": "https://youtu.be/" + filmID, "title": "", "level": "kita"},
		"no url":         {"title": "x"},
		"url null":       {"url": nil},
		"title null":     {"url": "https://youtu.be/" + filmID, "title": nil},
		"level null":     {"url": "https://youtu.be/" + filmID, "level": nil},
		"level empty":    {"url": "https://youtu.be/" + filmID, "level": ""},
		"title number":   {"url": "https://youtu.be/" + filmID, "title": 5},
	} {
		if got := papa.Post("/api/films", body).Status; got != 422 {
			t.Errorf("%s: %d", name, got)
		}
	}
	assertStatus(t, papa.Delete("/api/films/abc"), 422)
	assertStatus(t, papa.Post("/api/films", map[string]any{"url": "https://youtu.be/" + filmID}), 200)
}
