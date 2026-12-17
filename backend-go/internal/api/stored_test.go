package api_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
	"github.com/frankandreas/brightville/backend-go/internal/gallery"
)

// Not a test of Python's: what the tables hold after the same changes as testdata/stored_by_python.py makes through
// the Python backend's own functions (the golden file is what it wrote: times, JSON texts with the order of their keys,
// numbers and flags). The Python backend can open what the Go one wrote, and the other way round, only if this is the same.
func TestWhatIsStoredIsWhatPythonWrote(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	ok := func(answer *apitest.Response) {
		t.Helper()
		assertStatus(t, answer, 200)
	}
	at := func(day, hm string) { apitest.SetTime(t, "2026-11-"+day+" "+hm) }
	sound := func(stars int, key string) { ok(visit(mia, "school", stars, key)) }

	at("12", "10:00")
	sound(10, "v1")
	sound(10, "v2")
	ok(freeVisit(mia, "malen", "m1"))
	for i := 0; i < 8; i++ {
		sound(3, fmt.Sprintf("s%d", i))
	}
	ok(mia.Put("/api/look", map[string]any{"look": map[string]any{
		"body": "#4f8fe8", "hair": "buns", "hairColor": "#6b3b1f", "glasses": "round"}}))
	setMoney(t, w, 500, 0, 2)
	ok(buy(mia, "schal", "b1"))
	for _, c := range []struct{ day, item string }{{"13", "kappe"}, {"14", "tshirt"}} {
		at(c.day, "10:00")
		sound(10, "a"+c.day)
		sound(10, "b"+c.day)
		setMoney(t, w, 500, 20, 2)
		ok(buy(mia, c.item, "k"+c.day))
	}
	at("15", "10:00")
	sound(10, "a15")
	sound(10, "b15")
	setMoney(t, w, 500, 0, 2)
	ok(moebel(mia, "kaktus", "r1"))
	at("16", "10:00")
	sound(10, "a16")
	sound(10, "b16")
	setMoney(t, w, 500, 0, 2)
	ok(moebel(mia, "sonnenbild", "r2"))
	// The order of the keys of a request is the order they are applied in, and the order they are stored in
	ok(mia.Send(rawRequest(t, "PUT", "/api/worn", `{"worn": {"body": null, "head": "kappe", "back": "weg", "dach": "x"}}`, mia)))
	ok(mia.Send(rawRequest(t, "PUT", "/api/worn", `{"worn": {"neck": null, "body": "tshirt"}}`, mia)))
	ok(mia.Send(rawRequest(t, "PUT", "/api/room/placed", `{"placed": {"bild": null, "pflanze": "kaktus", "dach": "x"}}`, mia)))
	ok(mia.Send(rawRequest(t, "PUT", "/api/room/placed", `{"placed": {"bild": "sonnenbild"}}`, mia)))
	ok(play(mia, "arcade", "p1"))
	ok(mia.Post("/api/playtime", map[string]any{"seconds": 61}))
	ok(papa.Put("/api/players/2", map[string]any{"daily_goal": 3, "play_minutes": 20, "stars": 77, "level": "oberstufe"}))

	// Paintings and films. The painting numbers are the time in milliseconds: the clock stands still, so each is one more than
	// the last (they are not rounded away by the golden's time)
	ben := w.As("Ben")
	ok(keep(mia, "p-1", png, jpeg))
	ok(keep(mia, "p_2", jpeg, png))
	ok(keep(ben, "p-1", png, jpeg))
	ok(keep(mia, "p-1", jpeg, png))
	ok(mia.Delete("/api/paintings/p_2"))
	ok(keep(mia, "p_3", png, jpeg))
	for i := 0; i < gallery.MaxPaintings; i++ {
		ok(keep(ben, fmt.Sprintf("n%02d", i), png, jpeg))
	}
	ok(addFilm(papa, "https://youtu.be/dQw4w9WgXcQ", "  Lieder "))
	ok(papa.Post("/api/films", map[string]any{"url": "https://youtu.be/dQw4w9WgXcQ", "title": "Song", "level": "oberstufe"}))
	ok(addFilm(papa, "youtube.com/watch?v=aaaaaaaaaaa", ""))
	ok(papa.Delete("/api/films/3"))
	ok(addFilm(papa, "https://www.youtube.com/shorts/bbbbbbbbbbb", "Neu"))

	selects := map[string]string{
		"paintings": "SELECT person_id, id, hex(image), image_type, hex(thumb), thumb_type, updated FROM paintings ORDER BY rowid",
	}
	var out []string
	for _, table := range []string{"players", "events", "goal_days", "stickers", "looks", "outfits", "furniture", "rooms", "paintings", "films"} {
		out = append(out, "== "+table)
		query, found := selects[table]
		if !found {
			query = "SELECT * FROM " + table + " ORDER BY rowid"
		}
		rows, err := w.DB.Query(query)
		if err != nil {
			t.Fatal(err)
		}
		columns, _ := rows.Columns()
		for rows.Next() {
			values := make([]any, len(columns))
			pointers := make([]any, len(columns))
			for i := range values {
				pointers[i] = &values[i]
			}
			if err := rows.Scan(pointers...); err != nil {
				t.Fatal(err)
			}
			shown := make([]string, len(values))
			for i, v := range values {
				switch v := v.(type) {
				case nil:
					shown[i] = "None"
				case string:
					shown[i] = "'" + v + "'"
				default:
					shown[i] = fmt.Sprint(v)
				}
			}
			out = append(out, "("+strings.Join(shown, ", ")+")")
		}
		rows.Close()
	}
	want, err := os.ReadFile("testdata/stored_by_python.golden")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(out, "\n") + "\n"; got != string(want) {
		t.Errorf("stored rows differ from Python's\n--- got\n%s\n--- want\n%s", got, want)
	}
}
